// The accounts of the site in the active tab, to fill or to open, and below them
// those of other sites, to open only.

import { openAccount, type Away } from "./account";
import { openForm } from "./form";
import type { Failure, Other, Refused, Running, Unfilled, Viewed, WireError } from "./messages";
import { pattern, webURL } from "./origins";
import {
  $,
  element,
  ended,
  fail,
  from,
  given,
  icon,
  isolated,
  openWindow,
  pageIs,
  reveal,
  say,
  send,
  spelled,
  where,
  windowed,
} from "./ui";

let site: URL | null = null; // the URL of the tab, if it is a web page
// As the list was last read: the names of the accounts of other sites, whether
// it was read for the site in the heading, which the tab may have left, whether
// that site could be saved, and whether no account is of it.
let here = false;
let opens: string | undefined; // the page that an account added here is to open
let others = new Set<string>();
let addable = false;
let noneHere = true;
let offered = false; // the line of a refused agent has "Add account"
let wanted: string | undefined; // the account to focus once the list is drawn

const search = $<HTMLInputElement>("query");
const searching = () => !document.querySelector("search")!.hidden;
const middle = document.querySelector<HTMLElement>("#list > .middle")!;

const allowed = $<HTMLInputElement>("allowed");
const retry = $<HTMLButtonElement>("retry");

// Only those of this site, which alone can be filled.
const rows = () => [...$("accounts").querySelectorAll<HTMLButtonElement>("button:first-child")];
const row = (alias: string) => rows().find((button) => button.dataset.alias === alias);

// The rows that the search has not left out, of this site and then of others.
const results = () => [
  ...middle.querySelectorAll<HTMLButtonElement>("li:not([hidden]) > button:first-child"),
];

// A site as the heading and the rows have it.
const short = (origin: string) => origin.replace(/^https:\/\//, "");

// What to say of an account of another site, if the list was read for this one.
const away = (): Away | undefined =>
  site && here
    ? { site: short(site.origin), origin: addable ? site.origin : undefined }
    : undefined;

// Back on the list, which is read again where an account changed.
function back(changed: boolean): void {
  $("list").hidden = false;
  if (changed) {
    search.value = ""; // which could leave out what was saved
    // Not the list as it was.
    $("accounts").ariaBusy = $("others").ariaBusy = "true";
  }
  void load();
}

// Opens the form on a new account, with a name that is free.
function add(): void {
  // Only a name that a save takes: ValidateNewAlias in internal/vault.
  const name = site!.hostname;
  const free = !row(name) && !others.has(name) && /^[a-z0-9][a-z0-9._@+-]{0,63}$/i.test(name);
  $("list").hidden = true;
  openForm({ name: free ? name : "", sites: [opens ?? site!.origin] }, (saved) =>
    back(saved !== undefined),
  );
}

// Opens an account, whose form returns to it, and which returns to the list.
// With a site to add, its form is opened at once with that site, unsaved. read
// is the list being read again, where what was saved may be in another part now.
function open(alias: string, changed = false, add?: string, read?: Promise<void>): void {
  $("list").hidden = true;
  void openAccount(alias, {
    back: () => back(changed),
    now: add !== undefined,
    away: Promise.resolve(read).then(() => (row(alias) ? undefined : away())),
    fits: Promise.resolve(read).then(() => here && !!row(alias)),
    edit: (viewed, chosen) => {
      const given = { viewed, add: chosen ?? add };
      add = undefined; // "Edit" again is of the account as it is
      openForm(given, (saved) => {
        // Removed, saved as a new one, or saved with "Add this site".
        if (saved === "" || (chosen && saved !== undefined)) {
          wanted = saved;
          back(true);
          return;
        }
        const again = saved === undefined ? read : list();
        open(saved ?? alias, changed || saved !== undefined, undefined, again);
      });
    },
  });
}

// Says that an agent was refused here, and opens what may fix it.
function refused(found?: Refused): void {
  $("refused").hidden = !found;
  if (!found) return;
  const { reason, alias, add: adds } = found;
  $("refused").firstElementChild!.textContent = `Agent refused: ${reason}`;
  const button = $("refused").querySelector("button")!;
  // A new account is offered only where none is listed, which might be the one.
  button.hidden = !alias && (adds !== "account" || rows().length > 0);
  button.textContent = alias ? "Open" : "Add account";
  button.onclick = () => {
    if (!alias) add();
    else open(alias, false, adds === "site" ? site!.origin : undefined);
  };
}

// What keeps the accounts from being listed takes their place, until it is gone.
function stuck(error?: { message: string }): void {
  $("stuck").hidden = !error;
  if (!error) return;
  refused();
  for (const id of [
    "accounts",
    "empty",
    "nowhere",
    "others-title",
    "others",
    "omitted",
    "add",
    "unread",
  ])
    $(id).hidden = true;
  document.querySelector("search")!.hidden = true;
  $("found").textContent = "";
  fail(error.message, $("reason"));
  retry.focus();
}

// What the search looks in: the name and the sites.
const words = (alias: string, origins: string[]) =>
  [alias, ...origins.map(short)].join("\n").toLowerCase();

// Leaves in both parts of the list what the search finds, in a popup that keeps
// its size meanwhile, and marks what Enter in the search uses.
function filter(): void {
  // A site is found as the account's view has it, too.
  const query = short(search.value.trim().toLowerCase());
  const popup = $("list");
  if (query && popup.offsetHeight) popup.style.minHeight ||= `${popup.offsetHeight}px`;
  let found = 0;
  for (const part of [$("accounts"), $("others")]) {
    let here = 0;
    for (const item of part.querySelectorAll("li")) {
      item.hidden = !item.dataset.words!.includes(query);
      if (!item.hidden) here++;
    }
    part.hidden = !here;
    found += here;
  }
  $("others-title").hidden = $("others").hidden;
  const kept = !!query || !noneHere;
  $("empty").hidden = kept || !site || offered;
  $("nowhere").hidden = kept || !!site || others.size > 0 || !$("unread").hidden;
  // Said to a screen reader, and shown where there is nothing else to see.
  $("found").className = found ? "unseen" : "quiet";
  $("found").textContent = !query
    ? ""
    : found
      ? `${found} account${found === 1 ? "" : "s"} found`
      : "No accounts found";
  middle.querySelector(".next")?.classList.remove("next");
  results()[0]?.classList.add("next");
}

// A row of another site, which opens the account and never fills.
function otherRow({ alias, origins }: Other): HTMLElement {
  const name = element("b", "");
  name.append(isolated(alias));
  const where = element("small", "");
  where.append(isolated(short(origins[0] ?? "")));
  const named = element("span", "", { className: "named" });
  named.append(name, where);
  const button = element("button", "");
  button.append(named, icon("next"));
  button.onclick = () => open(alias);
  const item = element("li", "");
  item.dataset.words = words(alias, origins);
  item.append(button);
  return item;
}

async function list(): Promise<void> {
  const { result, error } = await send({ op: "list", window: from });
  $("accounts").ariaBusy = $("others").ariaBusy = null;
  stuck(error);
  if (error) return;
  // A window stays as its tab changes, and is headed by what is listed now.
  if (windowed && result.page !== site?.origin) await headed(webURL(result.page));
  others = new Set(result.others.map(({ alias }) => alias));
  here = result.page === site?.origin;
  opens = result.opens;
  addable = !!result.add;
  noneHere = !result.accounts.length;
  $("others").replaceChildren(...result.others.map(otherRow));
  $("accounts").replaceChildren(
    ...result.accounts.map((account) => {
      const { alias, username, origins, totp, site: savedFor } = account;
      const name = element("b", "");
      name.append(isolated(alias));
      const line = element("span", "");
      line.append(name);
      if (totp) line.append(element("small", "TOTP", { className: "chip" }));
      const under = element("span", "", { className: "under" });
      if (username && username !== alias) {
        const user = element("span", "", { className: "quiet", title: spelled(username) });
        user.append(isolated(username));
        under.append(user);
      }
      // Another host than this page's, where a person sees it before clicking.
      if (savedFor) under.append(element("span", savedFor));
      const named = element("span", "", { className: "named" });
      named.append(line, under);
      const fill = element("button", "");
      fill.dataset.alias = alias;
      const enter = icon("enter");
      enter.classList.add("enter");
      fill.append(named, enter, element("small", "", { className: "mark" }));
      fill.onclick = async () => {
        say("");
        const { error } = await send({ op: "fill", alias, ...where() });
        // With no answer, what runs would not tell whether this fill did.
        if (error) await showFailure({ alias, message: error.message });
        else await follow({ op: "fill", alias });
      };
      const more = element("button", "", { ariaLabel: `Open ${spelled(alias)}`, title: "Open" });
      more.append(icon("more"));
      more.onclick = () => open(alias);
      const item = element("li", "");
      item.dataset.words = words(alias, origins);
      item.append(fill, more);
      return item;
    }),
  );
  // What is left out is named, so that the list is not taken for the whole.
  const unread = result.unreadable ?? [];
  $("unread").hidden = !unread.length;
  $("unread").replaceChildren(
    "Cannot read ",
    ...unread.flatMap(({ name, token }, i) => {
      const what = name ? (token ? "token " : "") : token ? "a token" : "an account";
      return [i ? ", " : "", what, name ? isolated(name) : ""];
    }),
    ". Run acred account list.",
  );
  $("none").hidden = unread.length > 0;
  $("add").hidden = noneHere || !site;
  // Said during a search too, which does not look in those left out.
  const omitted = result.omitted ?? 0;
  $("omitted").hidden = !omitted;
  $("omitted").textContent = `${omitted} other account${omitted === 1 ? "" : "s"} not shown`;
  const many = result.accounts.length + result.others.length + omitted > 8;
  document.querySelector("search")!.hidden = !many;
  if (!many) search.value = "";
  // Whole again, for the size to be taken before the search leaves any out.
  $("list").style.minHeight = "";
  $("accounts").hidden = !result.accounts.length;
  $("others").hidden = $("others-title").hidden = !result.others.length;
  refused(result.refused);
  offered = noneHere && result.refused?.add === "account";
  filter();
  // Enter fills the first account of this site, as it did before there were
  // others. Where the line of a refused agent has "Add account", that is it.
  const first =
    (wanted && row(wanted)) ||
    (search.value ? search : rows()[0]) ||
    (offered ? $("refused").querySelector("button")! : undefined);
  wanted = undefined;
  // Not from the heading or the footer, where the person went before the list
  // came: the Enter meant for a button there would fill the row.
  if (document.activeElement?.closest("#list > header, #list > footer")) return;
  (first ?? (site ? $("first") : searching() ? search : results()[0]))?.focus();
}

const disable = (running: boolean) => {
  for (const button of document.querySelectorAll<HTMLButtonElement>(
    "#accounts button, #others button, #add, #first, #refused button",
  )) {
    button.disabled = running;
  }
};

// What can be done where a new password was saved and not filled.
function offers({ alias, saved_at, replaced_at }: Unfilled): void {
  const buttons = element("div", "");
  $("list").querySelector("[role=status]")!.append(buttons);
  const offer = (text: string, does: () => void) => {
    const button = element("button", text);
    button.onclick = does;
    buttons.append(button);
  };
  const ended = async (error: WireError | undefined, done: () => void) => {
    if (!error) return done();
    await showFailure({
      alias,
      message: error.message,
      saved: { alias, saved_at, replaced_at },
    });
  };
  const during = (waits: string) => {
    say(waits);
    disable(true);
  };
  const change = !!replaced_at;
  offer("Fill again", async () => {
    during("Filling…");
    const account = { alias, saved_at, change };
    const { error } = await send({ op: "refill", account, ...where() });
    disable(false);
    await ended(error, () => window.close());
  });
  if (!replaced_at) return;
  offer("Restore old password", async () => {
    during("Waiting for approval…");
    const { error } = await send({ op: "use", account: { alias, saved_at, replaced_at } });
    disable(false);
    await ended(error, () => say("Old password restored"));
  });
}

async function showFailure(failure: Failure): Promise<void> {
  const { alias, message, saved, done } = failure;
  const shown = row(alias);
  // Named where no row in sight has the name.
  if (done) say(message);
  else fail(message, undefined, shown && !shown.closest("li")!.hidden ? "" : alias);
  if (saved) offers(saved);
  shown?.focus();
  reveal();
  await send({ op: "seen" });
}

// Shows what runs until it ends. A fill that succeeds closes the popup, which
// gives the keyboard back to the page.
async function follow({ op, alias }: Running): Promise<void> {
  const filled = op === "fill" ? row(alias) : undefined;
  const mark = filled?.querySelector(".mark");
  disable(true);
  if (filled && mark) {
    filled.ariaBusy = "true";
    mark.textContent = "Filling…";
  } else say(op === "fill" ? "Filling…" : "Waiting for approval…");
  const { failure } = await ended(alias);
  if (op === "fill" && !failure) {
    window.close();
    return;
  }
  disable(false);
  if (filled && mark) {
    filled.ariaBusy = null;
    mark.textContent = "";
  }
  say("");
  if (op !== "fill") await list();
  if (failure) await showFailure(failure);
}

async function load(): Promise<void> {
  say("");
  retry.disabled = true;
  const { connected, error, missing, running, failure } = await send({ op: "state" });
  retry.disabled = false;
  $("setup").hidden = !missing;
  document.querySelector("footer")!.hidden = missing;
  if (missing) $("site").textContent = "Set up acred";
  else if (!connected) stuck({ message: `Not connected: ${error || "no answer"}` });
  if (!connected) return;
  await list();
  if (running) await follow(running);
  else if (failure) await showFailure(failure);
}

// The focus ring is for who uses the keyboard.
addEventListener("keydown", () => document.documentElement.classList.add("keys"), { once: true });

// The arrows go through "Add account" and both parts of the list as one, and a
// letter typed on a row goes to the search.
middle.onkeydown = (event) => {
  const focused = document.activeElement as HTMLElement;
  const item = focused.closest("li");
  const { key } = event;
  if (key === "ArrowDown" || key === "ArrowUp") {
    const targets = [...($("empty").hidden ? [] : [$("first")]), ...results()];
    const at = targets.indexOf((item?.firstElementChild as HTMLElement | null) ?? focused);
    if (at < 0) return;
    event.preventDefault();
    const next = targets[at + (key === "ArrowDown" ? 1 : -1)];
    if (next) next.focus();
    else if (key === "ArrowUp" && searching()) search.focus();
  } else if (searching() && item && key.length === 1 && key !== " " && !event.metaKey) {
    // AltGr, which types, is Control and Alt. The input then takes the letter.
    if (!event.ctrlKey || event.altKey) search.focus();
  }
};

search.oninput = () => {
  filter();
  middle.scrollTop = 0;
};
search.onkeydown = (event) => {
  if (event.isComposing) return;
  if (event.key === "Escape" && search.value) {
    // The first Escape empties the search, and only the next is the browser's,
    // which closes the popup.
    search.value = "";
    filter();
  } else if (event.key === "ArrowDown") ($("empty").hidden ? results()[0] : $("first"))?.focus();
  else if (event.key === "Enter") {
    // Not a row of a list that is about to be replaced.
    if (!$("accounts").ariaBusy && !event.repeat) results()[0]?.click();
  } else return;
  event.preventDefault();
};

$("add").onclick = $("first").onclick = add;
$("list-window").onclick = () => void openWindow([["list", ""]]);
$("settings").onclick = async () => {
  await chrome.runtime.openOptionsPage();
  window.close();
};
retry.onclick = load;

// The browser's access to the site, which agents need and the person's own fill
// does not.
async function access(): Promise<void> {
  const origins = [pattern(site!.href)!];
  const show = async () => (allowed.checked = await chrome.permissions.contains({ origins }));
  allowed.onchange = async () => {
    // A permission is asked for during the click, so nothing is awaited first.
    const asked = allowed.checked
      ? chrome.permissions.request({ origins })
      : chrome.permissions.remove({ origins });
    await asked.catch(() => {}); // such as for access the browser will not take back
    await show();
  };
  await show();
  $("access").hidden = false;
}

// The site of the tab, which the list is headed by.
async function headed(url: URL | null): Promise<void> {
  site = url;
  pageIs(url?.origin);
  $("site").textContent = url ? short(url.origin) : "acred";
  $("access").hidden = true;
  if (url) await access();
}

void (async () => {
  // Chrome allows a popup 600px, which its Page zoom makes more or fewer of the page's.
  void chrome.tabs.getZoomSettings().then(({ defaultZoomFactor = 1 }) => {
    const tallest = `${Math.floor(600 / defaultZoomFactor)}px`;
    document.documentElement.style.setProperty("--tallest", tallest);
  });
  if (windowed) document.body.className = "windowed";
  const account = given.get("account");
  // A window opened on the form closes once that is done with.
  if (windowed && (account === null ? !given.has("list") : given.has("edit"))) {
    $("list").hidden = true;
    const done = () => window.close();
    if (account === null) {
      openForm({ name: given.get("name") ?? "", sites: given.getAll("site") }, done, true);
    } else {
      const [add] = given.getAll("site");
      const edit = (viewed: Viewed) => openForm({ viewed, add }, done, true);
      await openAccount(account, { back: done, edit, now: true });
    }
    return;
  }
  if (!windowed) {
    // The click that opened this popup lets it read the tab's address.
    const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
    await headed(webURL(tab?.url));
  }
  if (account === null) await load();
  else open(account, false, undefined, list());
})();
