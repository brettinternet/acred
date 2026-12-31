// The worker answers the native host's four operations: pages, open, call, and
// close. For the extension's own pages and the keyboard shortcut it also asks the
// host to list, fill, save, and remove. It stores nothing but the instance's
// name, and nothing here may log a message or keep one: the arguments of a fill
// and of a save hold secrets.

const HOST = "io.github.brettinternet.acred";
const PROTOCOL = 2;
const NAME = /^[a-z0-9][a-z0-9_-]{0,31}$/;

// Below what the host reads, past which it would end.
const REPLY_LIMIT = 4 << 20;

let host; // the native messaging port
let script; // the digest the host was told
let connecting = false;
let state = { connected: false, error: "" };
let delay = 1000;
let retry;
const realms = new Map(); // realm ID -> the realm

// What the person asked of the host. Its request numbers are the extension's,
// apart from the host's: a message with an op is a request, one without an answer.
let asked = 1; // the hello is 1
const waiting = new Map(); // request number -> {op, resolve}
let filling; // {tab, alias} while a fill the person started runs
let changing; // {op, alias} while a save or removal does, which may wait for the person
let failure; // how the last of either failed, {alias, code, message}, until shown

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
    retry = undefined;
    const version = navigator.userAgent.match(/Chrome\/([0-9.]+)/)?.[1] ?? "0";
    const args = {
      protocol: PROTOCOL,
      script: (script = await scriptDigest()),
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
  for (const { op, resolve } of waiting.values()) {
    const left = ["save", "remove"].includes(op)
      ? "the change may not have been made"
      : "values may still be in the page";
    const message = `the connection to acred was lost; ${left}`;
    resolve({ error: { code: "browser_unavailable", message } });
  }
  waiting.clear();
  for (const id of [...realms.keys()]) close({ realm: id });
}

async function receive(port, { id, op, args, result, error }) {
  if (!op) {
    if (id !== 1) {
      if (port !== host) return;
      waiting.get(id)?.resolve({ result, error });
      waiting.delete(id);
      return;
    }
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
  if (!id || port !== host) return;
  // One page's answer must not take the other realms' host down with it.
  if (new TextEncoder().encode(JSON.stringify(reply)).length > REPLY_LIMIT) {
    reply = { id, error: { code: "browser_unavailable", message: "the answer is too long" } };
  }
  port.postMessage(reply);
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

// Whether an operation is one of the fill the person is waiting for, in its tab.
// Only the host marks one so: the socket carries no tab.
const person = (tab) => filling !== undefined && filling.tab === tab;

// Whether the person granted the site of a page. Access that only the click on
// the toolbar button gives does not count.
async function granted(address) {
  const origin = pattern(address);
  return origin !== null && chrome.permissions.contains({ origins: [origin] }).catch(() => false);
}

// Scheme, host, and port of an origin or a match pattern.
const parts = (origin) =>
  origin.match(/^(\*|https?):\/\/(\[[^\]]*\]|[^:/]*)(?::([0-9]+|\*))?/) ?? [];

// Whether a granted pattern covers some page of an account's origin, whose host
// may be *.domain and whose port may be *.
function overlaps(origin, grant) {
  const [, scheme, host, port] = parts(origin);
  const [, heldScheme, heldHost, heldPort] = parts(grant);
  if (heldScheme !== "*" && heldScheme !== scheme) return false;
  // A pattern without a port covers every port.
  if (port !== "*" && heldPort !== undefined && heldPort !== "*" && heldPort !== port) return false;
  if (heldHost === "*") return true;
  if (heldHost?.startsWith("*.")) return `.${host}`.endsWith(heldHost.slice(1));
  return host?.startsWith("*.") ? heldHost?.endsWith(host.slice(1)) : heldHost === host;
}

// Whether any site of an account's origins was granted.
async function grantedAny(origins) {
  const { origins: held = [] } = await chrome.permissions.getAll();
  return origins.some((origin) => held.some((grant) => overlaps(origin, grant)));
}

async function pages({ origins, tab: asking }) {
  const listed = [];
  if (asking !== undefined) {
    // The person's own fill sees their tab and no other.
    if (!person(asking)) throw revoked();
    const tab = await chrome.tabs.get(Number(asking)).catch(() => undefined);
    if (pattern(tab?.url)) listed.push({ id: asking, url: tab.url });
    return { pages: listed, permitted: true };
  }
  for (const tab of await chrome.tabs.query({})) {
    if (tab.url && (await granted(tab.url))) listed.push({ id: String(tab.id), url: tab.url });
  }
  return { pages: listed, permitted: origins ? await grantedAny(origins) : false };
}

const revoked = () =>
  refusal(
    "not_permitted",
    "the acred extension has no access to the tab's site; " +
      "open it in the browser, click the acred button, and allow the site",
  );

async function open({ page, realm, tab: asking }) {
  const tabId = /^[0-9]{1,15}$/.test(page) ? Number(page) : -1;
  // Registered before anything is awaited, so that a close finds it.
  // A realm of the person's fill lasts no longer than that fill.
  const by = asking !== undefined && person(asking) && page === asking ? filling : undefined;
  if (asking !== undefined && !by) throw revoked();
  const entry = { tabId, by, calls: new Map(), next: 0 };
  realms.set(realm, entry);
  const stillOpen = () => {
    if (realms.get(realm) !== entry) throw gone();
  };
  try {
    const tab = await chrome.tabs.get(tabId).catch(() => {
      throw refusal("no_matching_tab", "no tab has that target ID");
    });
    // A click's access shows the tab's address, and none other does here.
    if (entry.by ? !pattern(tab.url) : !(await granted(tab.url))) {
      throw revoked();
    }
    // The file is read again at each injection, and an unpacked one can change.
    const found = await scriptDigest();
    if (found !== script) {
      throw refusal(
        "browser_unavailable",
        `the extension's page script changed from SHA-256 ${script} to ${found}; ` +
          "reload the extension",
      );
    }
    stillOpen();
    const [injected] = await chrome.scripting.executeScript({
      target: { tabId, frameIds: [0] },
      files: ["page.js", "content.js"],
      injectImmediately: true,
    });
    stillOpen();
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
    stillOpen();
  } catch (e) {
    if (realms.get(realm) === entry) close({ realm });
    throw e.refusal ? e : gone();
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

async function call({ realm, op, arg }) {
  const entry = realms.get(realm);
  // The person can revoke the site while the realm is open.
  const permitted =
    entry?.port && (entry.by ? entry.by === filling : await granted(entry.port.sender.url));
  if (!entry?.port || realms.get(realm) !== entry) throw gone();
  if (!permitted) {
    close({ realm });
    throw revoked();
  }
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
  entry.connected?.(); // for an open that still waits
  for (const waiting of entry.calls.values()) waiting.reject(gone());
  return {};
}

const activeTab = async () =>
  (await chrome.tabs.query({ active: true, lastFocusedWindow: true }))[0];

// Gives the host a moment to answer the hello.
async function settled() {
  await connect();
  for (let i = 0; i < 20 && !state.connected && !state.error; i++) {
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
}

async function ask(op, args) {
  await settled();
  if (!state.connected) {
    const message = `acred is not connected: ${state.error || "no answer"}`;
    return { error: { code: "browser_unavailable", message } };
  }
  return new Promise((resolve) => {
    const id = ++asked;
    waiting.set(id, { op, resolve });
    try {
      host.postMessage({ id, op, args });
    } catch {
      drop(); // a port that closed and has not said so yet
    }
  });
}

// The accounts that may be filled on the active tab, by the address the browser
// gives for it.
async function list() {
  const address = (await activeTab())?.url;
  if (!pattern(address)) return { result: { accounts: [] } };
  return ask("list", { url: new URL(address).origin });
}

let marked; // the timer that takes a ✓ off the toolbar button

function badge(text) {
  clearTimeout(marked);
  if (text === "✓") marked = setTimeout(badge, 4000, "");
  return chrome.action.setBadgeText({ text });
}

// Marks how a fill, a save, or a removal ended. A change that was made and a
// form that was submitted are marked for a moment, a fill left to the person to
// send is not, and a failure, which holds no secret, is until a page shows it.
function ended(alias, error, done = true) {
  failure = error && { alias, code: error.code, message: error.message };
  return badge(error ? "!" : done ? "✓" : "");
}

// Saves or removes an account. It goes on if the page that asked closes, as a
// popup may when the host asks the person.
async function change(op, account) {
  if (changing) {
    const message = `the change of ${changing.alias} is still waiting to be confirmed`;
    return { error: { code: "not_permitted", message } };
  }
  // Of what was sent, only the name is kept.
  changing = { op, alias: String(account?.alias ?? "") };
  failure = undefined;
  await badge("");
  // As it came: the host takes or refuses the whole of it.
  const answered = await ask(op, account);
  const { alias } = changing;
  changing = undefined;
  await ended(alias, answered.error);
  return answered;
}

// Fills in the active tab: the account named, or else the one that fits. It goes
// on if the popup closes. At once is the shortcut, which opens the list if no one
// account fits.
async function fill(alias, atOnce) {
  if (filling) return;
  // Before anything is awaited, so that the popup's next question finds it.
  filling = { alias };
  failure = undefined;
  const tab = await activeTab();
  if (!pattern(tab?.url)) {
    filling = undefined;
    if (atOnce) {
      await popup();
      return;
    }
    // Chosen from a list of a page the tab has since left: the click's access
    // ended with it.
    const message = "the tab left the page the accounts were listed for; nothing was filled";
    await ended(alias, { code: "navigated", message });
    return;
  }
  filling.tab = String(tab.id);
  await badge("");
  const { result, error } = await ask("fill", { tab: filling.tab, alias });
  filling = undefined;
  if (atOnce && ["ambiguous_account", "no_matching_account"].includes(error?.code)) {
    await popup();
    return;
  }
  await ended(result?.alias ?? alias, error, result?.submitted);
}

// Fails when there is no window to open it in.
const popup = () => chrome.action.openPopup().catch(() => {});

chrome.commands.onCommand.addListener((command) => {
  if (command !== "fill") return;
  if (filling) popup();
  else fill("", true);
});

// What the browser says when no manifest names the host, as before acred is
// installed.
const NO_HOST = "Specified native messaging host not found.";

// The connection, and what runs or failed.
async function status() {
  await settled();
  const name = await instanceName();
  // Read together, so that what ends meanwhile is in one of them.
  const running = filling
    ? { op: "fill", alias: filling.alias }
    : changing && { op: changing.op, alias: changing.alias };
  return { name, ...state, missing: state.error === NO_HOST, running, failure };
}

async function rename(name) {
  if (NAME.test(name)) {
    await chrome.storage.local.set({ name });
    const old = host;
    drop();
    old?.disconnect();
    delay = 1000;
  }
  return status();
}

// The extension's own pages, and no web page or content script, ask for these.
const requests = {
  state: status,
  // The failure was shown.
  seen: async () => {
    failure = undefined;
    await badge("");
    return {};
  },
  list,
  // Answered before it ends: the popup asks for the state until then.
  fill: async ({ alias }) => {
    fill(String(alias), false);
    return {};
  },
  save: ({ account }) => change("save", account),
  remove: ({ account }) => change("remove", account),
  rename: ({ name }) => rename(name),
};

chrome.runtime.onMessage.addListener((message, sender, answer) => {
  if (sender.id !== chrome.runtime.id || !sender.url?.startsWith(chrome.runtime.getURL(""))) return;
  if (!Object.hasOwn(requests, message.op)) return;
  requests[message.op](message).then(answer);
  return true;
});

// Events that start the worker, or that find it without a host after one crashed.
chrome.runtime.onStartup.addListener(connect);
chrome.runtime.onInstalled.addListener(connect);
// A pending retry keeps its delay, however many tabs change meanwhile.
const wake = () => retry === undefined && connect();
chrome.tabs.onActivated.addListener(wake);
chrome.tabs.onUpdated.addListener(wake);
connect();
