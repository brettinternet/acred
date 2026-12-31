// The worker answers the native host's four operations: pages, open, call, and
// close. It stores nothing but the instance's name, and nothing here may log a
// message or keep one: a fill's arguments hold secrets.

const HOST = "io.github.brettinternet.acred";
const PROTOCOL = 1;
const NAME = /^[a-z0-9][a-z0-9_-]{0,31}$/;

let host; // the native messaging port
let connecting = false;
let state = { connected: false, error: "" };
let delay = 1000;
let retry;
const realms = new Map(); // realm ID -> the realm

const brand = () => {
  const brands = (navigator.userAgentData?.brands ?? []).map((b) => b.brand);
  return ["Google Chrome", "Microsoft Edge", "Brave"].find((b) => brands.includes(b)) ?? "Chromium";
};

async function instanceName() {
  const { name } = await chrome.storage.local.get("name");
  return name || brand().split(" ").at(-1).toLowerCase();
}

// The digest of the page script's exact bytes, which are what is injected.
async function scriptDigest() {
  const bytes = await (await fetch(chrome.runtime.getURL("page.js"))).arrayBuffer();
  const sum = await crypto.subtle.digest("SHA-256", bytes);
  return [...new Uint8Array(sum)].map((b) => b.toString(16).padStart(2, "0")).join("");
}

// An open native port keeps the worker running.
async function connect() {
  if (host || connecting) return;
  connecting = true;
  try {
    clearTimeout(retry);
    const version = navigator.userAgent.match(/Chrome\/([0-9.]+)/)?.[1] ?? "0";
    const args = {
      protocol: PROTOCOL,
      script: await scriptDigest(),
      name: await instanceName(),
      product: `${brand()}/${version}`,
    };
    const port = chrome.runtime.connectNative(HOST);
    host = port;
    port.onMessage.addListener((message) => receive(port, message));
    port.onDisconnect.addListener(() => {
      const reason = chrome.runtime.lastError?.message;
      if (host !== port) return;
      drop();
      // A refusal of the hello says more than the host's exit that follows it.
      state = { connected: false, error: state.error || reason || "the host exited" };
      retry = setTimeout(connect, delay);
      delay = Math.min(delay * 2, 30000);
    });
    state = { connected: false, error: "" };
    port.postMessage({ id: 1, op: "hello", args });
  } finally {
    connecting = false;
  }
}

function drop() {
  host = undefined;
  for (const id of [...realms.keys()]) close({ realm: id });
}

async function receive(port, { id, op, args, error }) {
  if (!op) {
    // The answer to the hello.
    state = { connected: !error, error: error?.message ?? "" };
    if (!error) delay = 1000;
    return;
  }
  const operation = { pages, open, call, close }[op];
  let reply;
  try {
    reply = { id, result: await operation(args) };
  } catch (e) {
    reply = {
      id,
      error: e.refusal ?? { code: "browser_unavailable", message: "the extension failed" },
    };
  }
  if (id && port === host) port.postMessage(reply);
}

function refusal(code, message) {
  return Object.assign(new Error(message), { refusal: { code, message } });
}

const gone = () => refusal("navigated", "the page navigated or closed");

// The match pattern of a web page's origin, or null.
function pattern(address) {
  if (!URL.canParse(address)) return null;
  const url = new URL(address);
  return /^https?:$/.test(url.protocol) ? `${url.protocol}//${url.host}/*` : null;
}

// Whether the person granted the site of a page. Access that only the click on
// the toolbar button gives does not count.
async function granted(address) {
  const origin = pattern(address);
  return origin !== null && chrome.permissions.contains({ origins: [origin] }).catch(() => false);
}

// Whether any site of an account's origin, which may be a wildcard of hosts, was
// granted.
async function grantedAny(origins) {
  const { origins: held = [] } = await chrome.permissions.getAll();
  for (const origin of origins) {
    const [scheme, suffix] = origin.split("://*.");
    if (suffix !== undefined) {
      const under = (p) => p.startsWith(`${scheme}://`) && p.endsWith(`.${suffix}/*`);
      if (held.some(under)) return true;
    }
    if (await chrome.permissions.contains({ origins: [`${origin}/*`] }).catch(() => false)) {
      return true;
    }
  }
  return false;
}

async function pages({ origins }) {
  const listed = [];
  for (const tab of await chrome.tabs.query({})) {
    if (tab.url && (await granted(tab.url))) listed.push({ id: String(tab.id), url: tab.url });
  }
  return { pages: listed, permitted: origins ? await grantedAny(origins) : false };
}

async function open({ page, realm }) {
  const tabId = /^[0-9]{1,15}$/.test(page) ? Number(page) : -1;
  const tab = await chrome.tabs.get(tabId).catch(() => {
    throw refusal("no_matching_tab", "no tab has that target ID");
  });
  if (!(await granted(tab.url))) {
    throw refusal(
      "not_permitted",
      "the acred extension has no access to the tab's site; " +
        "open it in the browser, click the acred button, and allow the site",
    );
  }
  const entry = { tabId, calls: new Map(), next: 0 };
  realms.set(realm, entry);
  try {
    const [injected] = await chrome.scripting.executeScript({
      target: { tabId, frameIds: [0] },
      files: ["page.js", "content.js"],
      injectImmediately: true,
    });
    entry.documentId = injected.documentId;
    const connected = new Promise((resolve) => (entry.connected = resolve));
    // Into the same document, or not at all.
    await chrome.scripting.executeScript({
      target: { tabId, documentIds: [entry.documentId] },
      func: (name) => globalThis.acredOpen(name),
      args: [realm],
      injectImmediately: true,
    });
    await connected;
  } catch {
    close({ realm });
    throw gone();
  }
  return {};
}

// A content script's port is the realm: the browser closes it when the document
// is replaced or the tab closes.
chrome.runtime.onConnect.addListener((port) => {
  const entry = realms.get(port.name);
  const { sender } = port;
  if (
    !entry ||
    entry.port ||
    sender.id !== chrome.runtime.id ||
    sender.tab?.id !== entry.tabId ||
    sender.documentId !== entry.documentId
  ) {
    port.disconnect();
    return;
  }
  entry.port = port;
  port.onMessage.addListener(({ id, value, failed }) => {
    const waiting = entry.calls.get(id);
    entry.calls.delete(id);
    if (failed) waiting?.reject(refusal("browser_unavailable", "the page script failed"));
    else waiting?.resolve(value ?? null);
  });
  port.onDisconnect.addListener(() => {
    void chrome.runtime.lastError; // set for a page put in the back/forward cache
    close({ realm: port.name });
  });
  entry.connected();
});

function call({ realm, op, arg }) {
  const entry = realms.get(realm);
  if (!entry?.port) throw gone();
  return new Promise((resolve, reject) => {
    const id = ++entry.next;
    entry.calls.set(id, { resolve, reject });
    entry.port.postMessage({ id, op, arg });
  });
}

function close({ realm }) {
  const entry = realms.get(realm);
  if (!entry) return {};
  realms.delete(realm);
  entry.port?.disconnect();
  for (const waiting of entry.calls.values()) waiting.reject(gone());
  return {};
}

// The popup, and no page or content script, asks for the state and renames.
chrome.runtime.onMessage.addListener((message, sender, answer) => {
  if (sender.id !== chrome.runtime.id || !sender.url?.startsWith(chrome.runtime.getURL(""))) return;
  (async () => {
    if (message.name !== undefined && NAME.test(message.name)) {
      await chrome.storage.local.set({ name: message.name });
      const old = host;
      drop();
      old?.disconnect();
      delay = 1000;
      await connect();
    } else {
      await connect();
    }
    // Give the host a moment to answer the hello.
    for (let i = 0; i < 20 && !state.connected && !state.error; i++) {
      await new Promise((resolve) => setTimeout(resolve, 50));
    }
    answer({ name: await instanceName(), ...state });
  })();
  return true;
});

// Events that start the worker, or that find it without a host after one crashed.
chrome.runtime.onStartup.addListener(connect);
chrome.runtime.onInstalled.addListener(connect);
chrome.tabs.onActivated.addListener(connect);
chrome.tabs.onUpdated.addListener(connect);
connect();
