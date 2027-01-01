// Realms: one document each, for the host to call, with the page script in the
// isolated world and the passkey script in the page's own. Nothing here may log a
// message or keep one: the arguments of a call hold secrets.

import { Refusal, scriptDigest, toldDigest, type Operations } from "./host";
import { overlaps, pattern } from "./origins";
import { filling, type Fill } from "./person";

// The function of passkey.js, to inject into a page.
importScripts("passkey.js");

interface Realm {
  tabId: number;
  framed?: boolean; // of a frame, whose page has to stay granted too
  by?: Fill; // the person's fill that opened it
  calls: Map<
    number,
    { op: string; resolve: (value: unknown) => void; reject: (error: Error) => void }
  >;
  next: number;
  documentId?: string;
  port?: chrome.runtime.Port;
  connected?: () => void;
}

const realms = new Map<string, Realm>(); // by ID

const gone = () => new Refusal("navigated", "the page navigated or closed");

const revoked = () =>
  new Refusal(
    "not_permitted",
    "acred has no access to this site; click the acred button there and allow the site",
  );

// Whether an operation is one of the fill the person is waiting for, in its tab.
// Only the host marks one so: the socket carries no tab.
const person = (tab: string) => filling !== undefined && filling.tab === tab;

// Whether the person granted the site of a page. Access that only the click on
// the toolbar button gives does not count.
async function granted(address: string | undefined): Promise<boolean> {
  const origin = pattern(address);
  return origin !== null && chrome.permissions.contains({ origins: [origin] }).catch(() => false);
}

// Whether any site of an account's origins was granted.
async function grantedAny(origins: string[]): Promise<boolean> {
  const { origins: held = [] } = await chrome.permissions.getAll();
  return origins.some((origin) => held.some((grant) => overlaps(origin, grant)));
}

async function pages({ origins, tab: asking }: Parameters<Operations["pages"]>[0]) {
  const listed: { id: string; url: string }[] = [];
  if (asking !== undefined) {
    // The person's own fill sees their tab and no other.
    if (!person(asking)) throw revoked();
    const tab = await chrome.tabs.get(Number(asking)).catch(() => undefined);
    if (tab?.url && pattern(tab.url)) listed.push({ id: asking, url: tab.url });
    return { pages: listed, permitted: true };
  }
  for (const tab of await chrome.tabs.query({})) {
    if (tab.url && (await granted(tab.url))) listed.push({ id: String(tab.id), url: tab.url });
  }
  return { pages: listed, permitted: origins ? await grantedAny(origins) : false };
}

const tabOf = (page: string) => (/^[0-9]{1,15}$/.test(page) ? Number(page) : -1);

// Whether the person granted the site of the page that a tab shows.
const grantedTab = async (tabId: number) =>
  granted((await chrome.tabs.get(tabId).catch(() => undefined))?.url);

// The documents below the tab's main frame that the browser lets the extension
// run a script in, each by its document ID.
async function frames({ page, tab: asking }: Parameters<Operations["frames"]>[0]) {
  if (asking !== undefined) {
    if (!person(asking) || page !== asking) throw revoked();
  } else if (!(await grantedTab(tabOf(page)))) throw revoked();
  const injected = await chrome.scripting
    .executeScript({
      target: { tabId: tabOf(page), allFrames: true },
      func: () => {},
      injectImmediately: true,
    })
    .catch(() => {
      throw gone();
    });
  return { frames: injected.filter((f) => f.frameId !== 0).map((f) => f.documentId) };
}

// Opens a tab, on a granted site alone, or any process of the person's could
// open pages.
async function create({ url }: Parameters<Operations["create"]>[0]) {
  if (!(await granted(url))) {
    const { host } = new URL(url);
    const message = `acred has no access to ${host}; open it, click the acred button, and allow the site`;
    throw new Refusal("not_permitted", message);
  }
  // A browser that runs with no window, as on macOS, has nowhere for a tab.
  const tab = await chrome.tabs
    .create({ url })
    .catch(async () => (await chrome.windows.create({ url }))?.tabs?.[0]);
  return { page: String(tab!.id) };
}

async function open({ page, realm, frame, tab: asking }: Parameters<Operations["open"]>[0]) {
  const tabId = tabOf(page);
  // Registered before anything is awaited, so that a close finds it.
  // A realm of the person's fill lasts no longer than that fill.
  const by = asking !== undefined && person(asking) && page === asking ? filling : undefined;
  if (asking !== undefined && !by) throw revoked();
  const entry: Realm = { tabId, by, framed: frame !== undefined, calls: new Map(), next: 0 };
  realms.set(realm, entry);
  const stillOpen = () => {
    if (realms.get(realm) !== entry) throw gone();
  };
  try {
    const tab = await chrome.tabs.get(tabId).catch(() => {
      throw new Refusal("no_matching_tab", "no tab has that target ID");
    });
    // A tab that was opened has no document, and no address, until its server
    // answers. That is a page on its way, not one of a site that was not granted.
    const unloaded = !tab.url || tab.url === "about:blank";
    if (!entry.by && unloaded && (await granted(tab.pendingUrl))) throw gone();
    // A click's access shows the tab's address, and none other does here.
    if (entry.by ? !pattern(tab.url) : !(await granted(tab.url))) {
      throw revoked();
    }
    // The file is read again at each injection, and an unpacked one can change.
    const found = await scriptDigest();
    if (found !== toldDigest()) {
      throw new Refusal(
        "browser_unavailable",
        "the extension's scripts changed; reload the extension",
        { browser_script: found, acred_script: toldDigest() },
      );
    }
    stillOpen();
    const [injected] = await chrome.scripting.executeScript({
      // A frame is opened by its document, and the page by whatever it shows now.
      target: frame ? { tabId, documentIds: [frame] } : { tabId, frameIds: [0] },
      files: ["page.js", "content.js"],
      injectImmediately: true,
    });
    stillOpen();
    const documentId = injected!.documentId;
    entry.documentId = documentId;
    const connected = new Promise<void>((resolve) => (entry.connected = resolve));
    // Into the same document, or not at all.
    await chrome.scripting.executeScript({
      target: { tabId, documentIds: [documentId] },
      func: ((name: string) => globalThis.acredOpen!(name)) as () => void, // args are untyped
      args: [realm],
      injectImmediately: true,
    });
    await connected;
    stillOpen();
  } catch (e) {
    if (realms.get(realm) === entry) close({ realm });
    if (e instanceof Refusal) throw e;
    // The browser says this of its own error page, which no script may enter.
    if (String(e).includes("showing error page")) {
      throw new Refusal("navigated", "the tab shows an error page", { error_page: true });
    }
    throw gone();
  }
  return {};
}

// A content script's port is the realm: the browser closes it when the document
// is replaced or the tab closes.
export function bind(port: chrome.runtime.Port): void {
  const entry = realms.get(port.name);
  const { sender } = port;
  if (
    !entry ||
    entry.port ||
    sender?.id !== chrome.runtime.id ||
    sender.tab?.id !== entry.tabId ||
    sender.documentId !== entry.documentId
  ) {
    port.disconnect();
    return;
  }
  entry.port = port;
  port.onMessage.addListener((message) => {
    const { id, value, failed } = message as { id: number; value?: unknown; failed?: boolean };
    const waiting = entry.calls.get(id);
    entry.calls.delete(id);
    // content.ts drops what was thrown, so the step is what can be said.
    if (failed) {
      const message = `the page script failed at ${waiting?.op}`;
      waiting?.reject(new Refusal("browser_unavailable", message));
    } else waiting?.resolve(value ?? null);
  });
  port.onDisconnect.addListener(() => {
    void chrome.runtime.lastError; // set for a page put in the back/forward cache
    close({ realm: port.name });
  });
  entry.connected!();
}

// Runs one operation of the passkey script in the page's own world, in the
// realm's document. The function goes in whole each time, so the page is left no
// name of it to replace. What it returns is the page's to choose, and the host's
// to refuse; what it threw is not repeated.
//
// A document ID does not hold the script to its document: one that the browser
// keeps to go back to still resolves, to whatever the tab shows now. So the
// realm's content script, which only runs in that document, is told a word that
// the function then requires of the document it finds itself in.
async function inPage(entry: Realm, op: string, arg: object): Promise<unknown> {
  const { tabId, documentId } = entry;
  const target = { tabId, documentIds: [documentId!] };
  const word = crypto.randomUUID();
  await tell(entry, "word", word);
  try {
    const [injected] = await chrome.scripting.executeScript({
      target,
      world: "MAIN",
      func: acredPasskey as () => void, // args are untyped
      args: [op, { ...arg, word }],
      injectImmediately: true,
    });
    // A script that threw has no result.
    const result = injected?.result as unknown;
    if (result !== null && result !== undefined) {
      if (typeof result === "object" && "moved" in result) throw gone();
      return result;
    }
  } catch (e) {
    if (e instanceof Refusal) throw e;
    // The error can be in the page's words.
  }
  // Rejects once the document is gone, and answers for none once it is left.
  await tell(entry, "word", "");
  throw new Refusal("browser_unavailable", `the passkey script failed at ${op}`);
}

// Sends an operation to the realm's content script, and waits for its answer.
function tell(entry: Realm, op: string, arg: unknown): Promise<unknown> {
  return new Promise((resolve, reject) => {
    const id = ++entry.next;
    entry.calls.set(id, { op, resolve, reject });
    entry.port!.postMessage({ id, op, arg });
  });
}

async function call({ realm, op, arg, main }: Parameters<Operations["call"]>[0]) {
  const entry = realms.get(realm);
  const port = entry?.port;
  // The person can revoke the site while the realm is open.
  const permitted =
    port &&
    (entry.by
      ? entry.by === filling
      : (await granted(port.sender?.url)) && (!entry.framed || (await grantedTab(entry.tabId))));
  if (!port || realms.get(realm) !== entry) throw gone();
  if (!permitted) {
    close({ realm });
    throw revoked();
  }
  if (!main) return tell(entry, op, arg);
  return new Promise((resolve, reject) => {
    const id = ++entry.next;
    // Kept until it ends or the realm closes, which fails it.
    entry.calls.set(id, { op, resolve, reject });
    void inPage(entry, op, arg as object)
      .then(resolve, reject)
      .finally(() => entry.calls.delete(id));
  });
}

function close({ realm }: Parameters<Operations["close"]>[0]) {
  const entry = realms.get(realm);
  if (!entry) return {};
  realms.delete(realm);
  entry.port?.disconnect();
  entry.connected?.(); // for an open that still waits
  for (const waiting of entry.calls.values()) waiting.reject(gone());
  return {};
}

export const operations: Operations = {
  pages,
  frames,
  create,
  open,
  call,
  close,
  dropped() {
    for (const realm of [...realms.keys()]) close({ realm });
  },
};
