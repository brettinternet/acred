// What the person started from the extension's pages, the shortcut, or the
// right-click menu: to list, view, fill, save, remove, import, show, and copy.
// Nothing here may log a message or keep one: the arguments of a fill, a save,
// and an import, and the answer to a show, hold secrets.

import { ask, connection, instanceName, unavailable } from "./host";
import type {
  Account,
  ExtensionRequest,
  Failure,
  Imported,
  Progress,
  Replies,
  Reveal,
  Status,
  Unfilled,
  WireError,
} from "./messages";
import { granted, pattern, webURL } from "./origins";

export interface Fill {
  alias: string;
  tab?: string;
}

export let filling: Fill | undefined; // while a fill the person started runs
export const BUSY = {
  error: { code: "not_permitted", message: "another fill is still running" },
};
// While a save, removal, import, use of a previous password, or change of one
// does, which may wait for the person.
type Changes = "save" | "remove" | "import" | "use" | "change" | "refill";
let changing: { op: Changes; alias: string } | undefined;
let failure: Failure | undefined; // how the last of these, or a show or copy, failed
// The new passwords that were saved and not filled, one to an account: its offers
// stay if filling or putting the old one back fails, and "Change password" fills
// it again.
const unfilled = new Map<string, Unfilled>();
// How the last import ended, until the settings page has shown it. It is lost
// with the worker.
let kept: { answered: Replies["import"]; failure?: Failure } | undefined;

// What the browser says when no manifest names the host, as before acred is
// installed.
const NO_HOST = "Specified native messaging host not found.";

const progress = (): Progress => ({
  // A change that fills a tab is one, and not a fill as well.
  running: changing ?? (filling && { op: "fill", alias: filling.alias }),
  failure,
});

const watchers = new Set<chrome.runtime.Port>();

// Tells a page of the extension what runs, now and at each change.
export function watch(port: chrome.runtime.Port): void {
  watchers.add(port);
  port.onDisconnect.addListener(() => {
    void chrome.runtime.lastError; // set for a page put in the back/forward cache
    watchers.delete(port);
  });
  port.postMessage(progress());
}

function changed(imported?: Imported): void {
  for (const port of watchers) {
    try {
      port.postMessage({ ...progress(), imported });
    } catch {
      watchers.delete(port); // closed, and has not said so yet
    }
  }
}

export async function status(): Promise<Status> {
  const state = await connection();
  const name = await instanceName();
  // Read together, so that what ends meanwhile is in one of them.
  return { name, ...state, missing: state.error === NO_HOST, ...progress() };
}

// Of the window named, or else of the one the person was last on.
async function activeTab(windowId?: number) {
  const of = windowId ? { windowId } : { lastFocusedWindow: true };
  return (await chrome.tabs.query({ active: true, ...of }))[0];
}

// The accounts that may be filled on the active tab, by the address the browser
// gives for it, and the name and sites of the others.
export async function list(windowId?: number): Promise<Replies["list"]> {
  const url = webURL((await activeTab(windowId))?.url);
  const page = url?.origin ?? "";
  // The host decides what of the path may be kept, and gives that back.
  const answered = await ask("list", { url: page, path: url?.pathname });
  return answered.error ? answered : { result: { ...answered.result, page } };
}

export const view = (alias: string): Promise<Replies["view"]> => ask("view", { alias });

let marked: number | undefined; // the timer that takes a ✓ off the toolbar button

function badge(text: string): Promise<void> {
  clearTimeout(marked);
  if (text === "✓") marked = setTimeout(badge, 4000, "");
  return chrome.action.setBadgeText({ text });
}

export async function seen(): Promise<void> {
  failure = undefined;
  changed();
  await badge("");
}

// Shows how a fill, a save, a removal, or a value asked for by a page that
// closed ended, which its caller no longer
// counts as running. A change that was made and a form that was submitted are
// marked for a moment, a fill left to the person to send is not, and a failure,
// which holds no secret, is until a page shows it.
async function ended(
  alias: string,
  error: WireError | undefined,
  done = true,
  imported?: Imported,
  note?: string, // said as a failure is, where none is
): Promise<void> {
  const saved = error?.details?.saved as Unfilled | undefined;
  failure = error && { alias, message: error.message, saved };
  if (!error && note) failure = { alias, message: note, done: true };
  changed(imported);
  // The mark only repeats what the pages show.
  await badge(error ? "!" : done && !note ? "✓" : "").catch(() => {});
}

// Gives the settings page how the last import ended, once. A failure it shows is
// off the toolbar button too.
export async function outcome(): Promise<Replies["outcome"]> {
  const shown = kept;
  kept = undefined;
  if (shown?.failure && shown.failure === failure) await seen();
  return { result: { last: shown?.answered } };
}

// Makes and fills a new password for an account. One that was saved and not
// filled is filled again, and no other is made, which would take the one the site
// has out of those that are kept. It is the account's while no password was
// replaced since, whatever else was edited.
export function changePassword(
  account: { alias: string; saved_at: string },
  replaced_at: string | undefined,
  at: { window?: number; page?: string },
) {
  const left = unfilled.get(account.alias);
  if (!left || left.replaced_at !== replaced_at) return change("change", account, at);
  unfilled.set(account.alias, { ...left, saved_at: account.saved_at });
  return change("refill", { ...account, change: !!replaced_at }, at);
}

// Keeps what is known of unfilled passwords after a change of the account that
// was sent under the name.
function remember(
  op: Changes,
  alias: string,
  sent: Partial<Account> | undefined,
  error: WireError | undefined,
): void {
  const saved = error?.details?.saved as Unfilled | undefined;
  if (saved) unfilled.set(saved.alias, saved);
  if (error) return;
  const left = unfilled.get(alias);
  // Filled, put back, removed, or a new account of the name.
  if (op !== "save" || !sent?.replaces) unfilled.delete(alias);
  // An edit that renames it leaves the password.
  else if (left && sent.alias && sent.alias !== alias) {
    unfilled.delete(alias);
    unfilled.set(sent.alias, { ...left, alias: sent.alias });
  }
}

// Saves or removes an account, uses a previous password of it, imports a file,
// or changes or fills again the password of an account. It goes on if the page
// that asked closes, as a popup may when the host asks the person.
export async function change<Op extends Changes>(
  op: Op,
  args: Extract<ExtensionRequest, { op: Op }>["args"] | undefined,
  // Where a fill is to go, as fill takes it.
  at: { window?: number; page?: string } = {},
): Promise<Replies[Op]> {
  if (changing) {
    const message = "another change is still waiting to be confirmed";
    return { error: { code: "not_permitted", message } };
  }
  // Of what was sent, only the name is kept: the one the list still has.
  const sent = args as Partial<Account> | undefined;
  const alias = String(sent?.replaces?.alias ?? sent?.alias ?? "");
  // A password that is made or changed is filled into the tab, which takes the
  // access of the person's click, as their fill does.
  const fills = op === "change" || op === "refill" || !!sent?.generate_password;
  if (fills && filling) {
    const message = "a fill is still running";
    return { error: { code: "not_permitted", message } };
  }
  const savedAt = (args as { saved_at?: string } | undefined)?.saved_at;
  changing = { op, alias };
  failure = undefined;
  if (op === "import") kept = undefined;
  let answered: Replies[Op];
  const running: Fill | undefined = fills ? { alias } : undefined;
  filling ??= running;
  try {
    changed();
    await badge("");
    let refused: string | undefined;
    if (running) {
      const tab = await activeTab(at.window);
      const page = webURL(tab?.url)?.origin;
      if (at.window && !tab) {
        refused = "the window acred was opened from is closed";
      } else if (at.page !== undefined && page !== at.page) {
        refused = "the tab left the page acred was opened on";
      } else if (page !== undefined && at.page !== undefined) {
        running.tab = String(tab!.id);
        (args as { tab?: string }).tab = running.tab;
      } else if (op !== "save") {
        // A save goes ahead without a tab, and fills nothing.
        refused = "the tab shows no page to fill";
      }
    }
    if (refused) {
      const made = op === "refill" ? "filled" : "saved";
      answered = { error: { code: "navigated", message: `${refused}, so nothing was ${made}` } };
    } else {
      // As it came: the host takes or refuses the whole of it.
      const asked = ask(op, args as never);
      args = undefined; // nothing of it is kept once it is sent
      answered = (await asked) as Replies[Op];
    }
  } catch {
    answered = unavailable("the extension failed; the change may not have been made");
  }
  changing = undefined;
  if (running && filling === running) filling = undefined;
  const { error } = answered;
  // A new password that is still saved and not filled keeps its offers.
  const left = unfilled.get(alias);
  if ((op === "use" || op === "refill") && error && left && left.saved_at === savedAt) {
    error.details = { ...error.details, saved: left };
  }
  remember(op, alias, sent, error);
  const imported = op === "import" ? (answered.result as Imported | undefined) : undefined;
  // A form left to the person to send is not marked.
  const filled = !!(answered.result as { filled?: boolean } | undefined)?.filled;
  // A password made for a page that was not filled with it is said, also by the
  // popup opened next where this one closed behind the question.
  const nowhere = !!sent?.generate_password && !!at.page && !filled;
  const note = nowhere ? "Saved; nothing was filled" : undefined;
  const done = ended(alias, answered.error, !filled, imported, note);
  // Before a page that was told of the end asks for it.
  if (op === "import") kept = { answered: answered as Replies["import"], failure };
  await done;
  return answered;
}

// Shows or copies one value for the page at the other end of the port. The value
// goes there once and is held nowhere else. With the page gone it is dropped,
// and the toolbar button says how it ended.
export function reveal(port: chrome.runtime.Port): void {
  let gone = false;
  port.onDisconnect.addListener(() => {
    void chrome.runtime.lastError; // set for a page put in the back/forward cache
    gone = true;
  });
  const once = async ({ op, alias, field, saved_at, replaced_at }: Reveal) => {
    port.onMessage.removeListener(once);
    let answered: Replies["show" | "copy"];
    try {
      answered = await ask(op, { alias, field, saved_at, replaced_at });
    } catch {
      answered = unavailable("the extension failed");
    }
    if (!gone) {
      try {
        port.postMessage(answered);
        return;
      } catch {} // closed, and has not said so yet
    }
    let { error } = answered;
    if (!error && op === "show") {
      const message = "the popup closed before the value came; show it again";
      error = { code: "browser_unavailable", message };
    }
    await ended(String(alias), error);
  };
  port.onMessage.addListener(once);
}

// Whether the page that follows a sign-in, given a moment, shows that the site
// took the password: "done" does not, since a page may show its form again. A
// page that cannot be read does not either.
async function passwordGone(tabId: number): Promise<boolean> {
  await new Promise((resolve) => setTimeout(resolve, 2000));
  try {
    const frames = await chrome.scripting.executeScript({
      target: { tabId, allFrames: true },
      func: () => {
        const asks = (root: Document | ShadowRoot): boolean =>
          !!root.querySelector("input[type=password i]") ||
          [...root.querySelectorAll("*")].some((el) => !!el.shadowRoot && asks(el.shadowRoot));
        return asks(document);
      },
    });
    return frames.every((frame) => frame.result === false);
  } catch {
    return false;
  }
}

// Opens a tab and returns its ID. A browser that runs with no window, as on
// macOS, has nowhere for a tab.
export async function newTab(url: string, windowId?: number): Promise<string> {
  const tab = await chrome.tabs
    .create(windowId ? { url, windowId } : { url })
    .catch(async () => (await chrome.windows.create({ url }))?.tabs?.[0]);
  // The view that asked may be in a window of its own.
  if (windowId) await chrome.windows.update(tab!.windowId, { focused: true }).catch(() => {});
  return String(tab!.id);
}

// How a fill ended: done is a sign-in that the site took, and note what to say of
// one that did not fail.
interface Outcome {
  error?: WireError;
  done?: boolean;
  note?: string;
}

// Has acred fill the tab of the fill that runs, which opened says was opened for
// it.
async function signIn(running: Fill, opened = false): Promise<Outcome> {
  const tab = running.tab!;
  try {
    const { alias } = running;
    const answered = await ask("fill", { tab, alias, ...(opened && { opened }) });
    let { error } = answered;
    // A sign-in that got past its first page says how it ended. One that did
    // not end well says so, and what to do. A first page that was left to the
    // person is theirs to finish, with the cursor in it.
    const { ended: how, steps, advice = "", refusal, submitted } = answered.result ?? {};
    const toThem = how === "not_submitted" && steps === 1;
    if (how === "failed") {
      error = refusal;
    } else if (advice && !toThem) {
      error = { code: how!, message: advice };
    }
    // A refusal that says "this account" also says which, for the shortcut and
    // the menu, which named none.
    running.alias = answered.result?.alias ?? (alias || String(error?.details?.alias ?? ""));
    const done = !!submitted && (how ?? "done") === "done";
    // A password that was saved and not filled is the site's once it signed in,
    // and "Change password" then makes another. A frame of another origin, which
    // may not be read, keeps it.
    const { filled = [], frame, no_form: noForm } = answered.result ?? {};
    const signedIn = done && !frame && filled.includes("password");
    if (signedIn && unfilled.has(running.alias) && (await passwordGone(Number(tab)))) {
      unfilled.delete(running.alias);
    }
    return { error, done, note: noForm && `Opened ${noForm} · no sign-in form there` };
  } catch {
    return unavailable("the extension failed; values may still be in the page");
  }
}

// Opens the account's page in a new tab, and signs in there if the person
// allowed the site: a click gives no access to a tab that it opens. It goes on
// if the popup closes, as it does once the tab has the focus.
export async function open(
  alias: string,
  url: string,
  windowId?: number,
): Promise<Replies["open"]> {
  if (!webURL(url)) return unavailable("the account has no page to open");
  const signsIn = await granted(url);
  if (!signsIn) {
    await newTab(url, windowId);
    return { result: null };
  }
  if (filling) return BUSY;
  const running: Fill = { alias };
  filling = running;
  failure = undefined;
  try {
    changed();
    await badge("");
    running.tab = await newTab(url, windowId);
  } catch {
    filling = undefined;
    changed();
    return unavailable("the browser opened no tab");
  }
  void signIn(running, true).then(({ error, done, note }) => {
    filling = undefined;
    return ended(running.alias, error, done, undefined, note);
  });
  return { result: null };
}

// Fills in the active tab: the account named, or else the one that fits. It goes
// on if the popup closes. At once is the shortcut or the menu, which open the
// list if no one account fits.
export async function fill(
  alias: string,
  atOnce: boolean,
  windowId?: number,
  page?: string,
): Promise<void> {
  if (filling) return;
  // Before anything is awaited, so that the popup's next question finds it.
  const running: Fill = { alias };
  filling = running;
  failure = undefined;
  let error: WireError | undefined;
  let done: boolean | undefined = false;
  let choose = false;
  try {
    changed();
    const tab = await activeTab(windowId);
    if (windowId && !tab) {
      const message = "the window acred was opened from is closed; open acred on the page to fill";
      error = { code: "navigated", message };
    } else if (!pattern(tab?.url) || (page !== undefined && webURL(tab!.url)?.origin !== page)) {
      choose = atOnce;
      // Chosen from a list of a page the tab has since left: the click's access
      // ended with it.
      const message = "the tab left the page the accounts were listed for; nothing was filled";
      error = { code: "navigated", message };
    } else {
      running.tab = String(tab!.id);
      await badge("");
      ({ error, done } = await signIn(running));
      choose =
        atOnce && ["ambiguous_account", "no_matching_account"].includes(error?.code as string);
    }
  } catch {
    error = unavailable("the extension failed; nothing was filled").error;
  }
  filling = undefined;
  if (choose) {
    changed();
    await popup();
    return;
  }
  await ended(running.alias, error, done);
}

// Fails when there is no window to open it in.
const popup = () => chrome.action.openPopup().catch(() => {});

export function shortcut(): void {
  if (filling) void popup();
  else void fill("", true);
}
