// Realms: the page script in one document each, for the host to call. Nothing
// here may log a message or keep one: the arguments of a call hold secrets.

import { Refusal, scriptDigest, toldDigest, type Operations } from "./host";
import { overlaps, pattern } from "./origins";
import { filling, type Fill } from "./person";

interface Realm {
  tabId: number;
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

async function open({ page, realm, tab: asking }: Parameters<Operations["open"]>[0]) {
  const tabId = /^[0-9]{1,15}$/.test(page) ? Number(page) : -1;
  // Registered before anything is awaited, so that a close finds it.
  // A realm of the person's fill lasts no longer than that fill.
  const by = asking !== undefined && person(asking) && page === asking ? filling : undefined;
  if (asking !== undefined && !by) throw revoked();
  const entry: Realm = { tabId, by, calls: new Map(), next: 0 };
  realms.set(realm, entry);
  const stillOpen = () => {
    if (realms.get(realm) !== entry) throw gone();
  };
  try {
    const tab = await chrome.tabs.get(tabId).catch(() => {
      throw new Refusal("no_matching_tab", "no tab has that target ID");
    });
    // A click's access shows the tab's address, and none other does here.
    if (entry.by ? !pattern(tab.url) : !(await granted(tab.url))) {
      throw revoked();
    }
    // The file is read again at each injection, and an unpacked one can change.
    const found = await scriptDigest();
    if (found !== toldDigest()) {
      throw new Refusal(
        "browser_unavailable",
        "the extension's page script changed; reload the extension",
        { browser_script: found, acred_script: toldDigest() },
      );
    }
    stillOpen();
    const [injected] = await chrome.scripting.executeScript({
      target: { tabId, frameIds: [0] },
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
    throw e instanceof Refusal ? e : gone();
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

async function call({ realm, op, arg }: Parameters<Operations["call"]>[0]) {
  const entry = realms.get(realm);
  const port = entry?.port;
  // The person can revoke the site while the realm is open.
  const permitted = port && (entry.by ? entry.by === filling : await granted(port.sender?.url));
  if (!port || realms.get(realm) !== entry) throw gone();
  if (!permitted) {
    close({ realm });
    throw revoked();
  }
  return new Promise((resolve, reject) => {
    const id = ++entry.next;
    entry.calls.set(id, { op, resolve, reject });
    port.postMessage({ id, op, arg });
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
  open,
  call,
  close,
  dropped() {
    for (const realm of [...realms.keys()]) close({ realm });
  },
};
