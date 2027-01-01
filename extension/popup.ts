// The accounts of the site in the active tab, to fill or to open.

import { openAccount } from "./account";
import { openForm, windowed } from "./form";
import {
  PROGRESS,
  type Failure,
  type Listed,
  type Progress,
  type Refused,
  type Running,
} from "./messages";
import { pattern, webURL } from "./origins";
import { $, element, fail, isolated, reveal, say, send, spelled } from "./ui";

let site: URL | null = null; // the URL of the tab, if it is a web page

const allowed = $<HTMLInputElement>("allowed");
const retry = $<HTMLButtonElement>("retry");

const rows = () => [...$("accounts").querySelectorAll<HTMLButtonElement>("button:first-child")];
const row = (alias: string) => rows().find((button) => button.dataset.alias === alias);

// Back on the list, which is read again where an account changed.
function back(changed: boolean): void {
  $("list").hidden = false;
  if (changed) $("accounts").ariaBusy = "true"; // not the list as it was
  void load();
}

// Opens the form on a new account, with a name that is free.
function add(): void {
  // Only a name that a save takes: ValidateNewAlias in internal/vault.
  const name = site!.hostname;
  const free = !row(name) && /^[a-z0-9][a-z0-9._@+-]{0,63}$/i.test(name);
  $("list").hidden = true;
  openForm({ name: free ? name : "", sites: [site!.origin] }, (saved) => back(saved !== undefined));
}

// Opens an account, whose form returns to it, and which returns to the list.
// With a site to add, its form is opened at once with that site, unsaved.
function open(alias: string, changed = false, add?: string): void {
  $("list").hidden = true;
  void openAccount(alias, {
    back: () => back(changed),
    now: add !== undefined,
    edit: (viewed) => {
      const given = { viewed, add };
      add = undefined; // "Edit" again is of the account as it is
      openForm(given, (saved) => {
        if (saved === "")
          back(true); // removed, or saved as a new one
        else open(saved ?? alias, changed || saved !== undefined);
      });
    },
  });
}

// Says that an agent was refused here, and opens what may fix it.
function refused(found?: Refused): void {
  $("refused").hidden = !found;
  if (!found) return;
  const { reason, alias, unreadable } = found;
  $("refused").firstElementChild!.textContent = `Agent refused: ${reason}`;
  const button = $("refused").querySelector("button")!;
  // The list names what cannot be read.
  button.hidden = !!unreadable;
  button.textContent = alias ? "Open" : "Add account";
  // One that is not listed is not for this site yet.
  button.onclick = () => {
    if (!alias) add();
    else open(alias, false, row(alias) ? undefined : site!.origin);
  };
}

// What keeps the accounts from being listed takes their place, until it is gone.
function stuck(error?: { message: string }): void {
  $("stuck").hidden = !error;
  if (!error) return;
  refused();
  $("accounts").hidden = $("empty").hidden = $("add").hidden = $("unread").hidden = true;
  fail(error.message, $("reason"));
  retry.focus();
}

async function list(): Promise<void> {
  const { result, error } = await send({ op: "list" });
  $("accounts").ariaBusy = null;
  stuck(error);
  if (error) return;
  $("accounts").hidden = !result.accounts.length;
  $("accounts").replaceChildren(
    ...result.accounts.map((account) => {
      const { alias, username, totp, site: savedFor } = account;
      const named = element("span", "");
      const name = element("b", "");
      name.append(isolated(alias));
      named.append(name);
      if (username && username !== alias) {
        const under = element("span", "", { className: "quiet", title: spelled(username) });
        under.append(isolated(username));
        named.append(under);
      }
      const fill = element("button", "");
      fill.dataset.alias = alias;
      // Another host than this page's, where a person sees it before clicking.
      // Without TOTP, "Filling…" takes the host's place, so that the row keeps its height.
      const side = element("span", "", { className: totp ? "side" : "side alone" });
      if (savedFor) side.append(element("small", savedFor));
      side.append(element("small", totp ? "TOTP" : "", { className: "mark" }));
      fill.append(named, side);
      fill.onclick = async () => {
        say("");
        const { error } = await send({ op: "fill", alias });
        // With no answer, what runs would not tell whether this fill did.
        if (error) await showFailure({ alias, message: error.message });
        else await follow({ op: "fill", alias });
      };
      const more = element("button", "⋯", { ariaLabel: `Open ${spelled(alias)}`, title: "Open" });
      more.onclick = () => open(alias);
      const item = element("li", "");
      item.append(fill, more);
      return item;
    }),
  );
  const none = !result.accounts.length;
  $("empty").hidden = !none;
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
  $("add").hidden = none;
  refused(result.refused);
  // The line has the button already.
  if (none && result.refused && !result.refused.alias && !result.refused.unreadable) {
    $("empty").hidden = true;
    $("refused").querySelector("button")!.focus();
    return;
  }
  (none ? $("first") : rows()[0]!).focus();
}

const disable = (running: boolean) => {
  for (const button of document.querySelectorAll<HTMLButtonElement>(
    "#accounts button, #add, #first, #refused button",
  )) {
    button.disabled = running;
  }
};

async function showFailure(failure: Failure): Promise<void> {
  const { alias, message } = failure;
  const shown = row(alias);
  fail(message, undefined, shown ? "" : alias);
  shown?.focus();
  reveal();
  await send({ op: "seen" });
}

// Waits until the worker says that nothing runs, and how the last of it failed.
const ended = (alias: string) =>
  new Promise<Progress>((resolve) => {
    const port = chrome.runtime.connect(undefined, { name: PROGRESS });
    port.onMessage.addListener((message) => {
      const now = message as Progress;
      if (now.running) return;
      port.disconnect();
      resolve(now);
    });
    port.onDisconnect.addListener(() => {
      const message = "the extension stopped before it said how this ended";
      resolve({ failure: { alias, message } });
    });
  });

// Shows what runs until it ends. A fill that succeeds closes the popup, which
// gives the keyboard back to the page.
async function follow({ op, alias }: Running): Promise<void> {
  const filled = op === "fill" ? row(alias) : undefined;
  const mark = filled?.querySelector(".mark");
  const note = mark?.textContent ?? "";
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
    mark.textContent = note;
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
  $("nowhere").hidden = !connected || !!site;
  if (missing) $("site").textContent = "Set up acred";
  else if (!connected) stuck({ message: `Not connected: ${error || "no answer"}` });
  if (!connected) return;
  if (site) await list();
  else stuck();
  if (running) await follow(running);
  else if (failure) await showFailure(failure);
}

// The focus ring is for who uses the keyboard.
addEventListener("keydown", () => document.documentElement.classList.add("keys"), { once: true });

$("accounts").onkeydown = (event) => {
  if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return;
  event.preventDefault();
  const item = document.activeElement?.closest("li");
  const next = event.key === "ArrowDown" ? item?.nextElementSibling : item?.previousElementSibling;
  (next?.firstChild as HTMLElement | null | undefined)?.focus();
};

$("add").onclick = $("first").onclick = add;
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

void (async () => {
  // Chrome allows a popup 600px, which its Page zoom makes more or fewer of the page's.
  void chrome.tabs.getZoomSettings().then(({ defaultZoomFactor = 1 }) => {
    const tallest = `${Math.floor(600 / defaultZoomFactor)}px`;
    document.documentElement.style.setProperty("--tallest", tallest);
  });
  if (windowed) {
    document.body.className = "page";
    $("list").hidden = true;
    const given = new URLSearchParams(location.hash.slice(1));
    const account = given.get("account");
    const [added] = given.getAll("site");
    const done = () => window.close();
    if (account === null) {
      openForm({ name: given.get("name") ?? "", sites: given.getAll("site") }, done);
    } else {
      await openAccount(account, { edit: (viewed) => openForm({ viewed, add: added }, done) });
    }
    return;
  }
  // The click that opened this popup lets it read the tab's address.
  const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
  site = webURL(tab?.url);
  if (site) {
    $("site").textContent = site.protocol === "https:" ? site.host : site.origin;
    await access();
  }
  await load();
})();
