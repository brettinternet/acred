// What an account holds, which the host tells without any stored secret. The
// username and the fields that are not secret are copied here, by the page. A
// secret is copied by the host, and one that is shown is held by its place in the
// page alone, until it hides. Nothing here may log a value or keep one.

import type { Reveal, Viewed } from "./messages";
import { granted, webURL } from "./origins";
import {
  $,
  askSecret,
  becomes,
  element,
  fail,
  from,
  isolated,
  openWindow,
  reveal,
  say,
  send,
  spelled,
  where,
  whole,
  type Does,
} from "./ui";

const LABELS: Record<string, string> = {
  username: "Username",
  password: "Password", // gitleaks:allow
  totp: "TOTP code",
  passkey: "Passkey",
};

const SHOWN_FOR = 45_000; // how long a shown value stays

// Of an account that may not be filled on the page: that page's site, and the
// origin to add to the account, where it could be saved.
export interface Away {
  site: string;
  origin?: string;
}

// Where an account view goes.
export interface Ways {
  back: () => void;
  edit: (viewed: Viewed, add?: string) => void; // add: the form with that site
  now?: boolean; // the form at once, over a list to go back to
  away?: Promise<Away | undefined>;
  fits?: Promise<boolean>; // the account may be filled on the page
}

const values = $("values");
const edit = $<HTMLButtonElement>("edit");
const close = $<HTMLButtonElement>("close");
const openPage = $<HTMLButtonElement>("open");
const addSite = $<HTMLButtonElement>("add-site");
const apart = $<HTMLButtonElement>("account-window");
const changePassword = $<HTMLButtonElement>("change");

let opened = 0; // so that a slow answer does not draw over a later one
let hiders: (() => void)[] = []; // one for each value that may be shown
let waiting = false; // for a value that was asked for

const hideAll = () => hiders.forEach((hide) => hide());
// A page that is kept to go back to keeps no value.
addEventListener("pagehide", hideAll);

// While a value is waited for, only "Back" and "Hide" do anything. The others
// among the values keep the focus, so they are not disabled.
function mark(): void {
  for (const button of values.querySelectorAll("button"))
    button.ariaDisabled = waiting && button.dataset.does !== "Hide" ? "true" : null;
  for (const button of [edit, openPage, addSite, apart, changePassword]) button.disabled = waiting;
}
values.addEventListener(
  "click",
  (event) => {
    if ((event.target as Element).closest('[aria-disabled="true"]')) event.stopPropagation();
  },
  true,
);

// Checks the button off for a moment, and says so to a screen reader.
function copied(button: HTMLButtonElement): () => void {
  let timer: number | undefined;
  return () => {
    becomes(button, "Copied", button.ariaLabel!);
    say("Copied", true);
    clearTimeout(timer);
    timer = setTimeout(() => {
      becomes(button, "Copy", button.ariaLabel!);
      const status = $("account").querySelector("[role=status]")!;
      if (status.textContent === "Copied") say("");
    }, 2000);
  };
}

function action(does: Does, what: string): HTMLButtonElement {
  const button = element("button", "");
  becomes(button, does, `${does} ${what}`);
  return button;
}

function copy(what: string, value: string): HTMLButtonElement {
  const button = action("Copy", what);
  const done = copied(button);
  button.onclick = async () => {
    say("");
    try {
      await navigator.clipboard.writeText(value);
    } catch {
      fail("the browser did not let acred copy this");
      return;
    }
    done();
  };
  return button;
}

// One label with what is under it, and its buttons beside them. Apart, the label
// and what is under it are a list of their own, which the buttons can go under.
function item(
  label: string | Node,
  values: (string | Node)[],
  buttons: HTMLButtonElement[] = [],
  apart = false,
) {
  const row = element("div", "");
  const said = apart ? element("dl", "") : row;
  if (apart) {
    row.className = "apart";
    row.append(said);
  }
  const named = element("dt", "");
  named.append(label);
  said.append(named);
  for (const value of values) {
    const under = element("dd", "");
    under.append(value);
    said.append(under);
  }
  if (buttons.length) {
    const tools = element(apart ? "div" : "dd", "", { className: "tools" });
    tools.append(...buttons);
    row.append(tools);
  }
  return row;
}

// Asks the host for one value. Nothing is returned where it refused, or the view
// was left, by which its answer is dropped.
async function asked<Op extends Reveal["op"]>(
  op: Op,
  viewed: Viewed,
  field: string,
  replaced_at?: string,
) {
  const own = opened;
  // A code may be waited for, as a fill waits.
  say(viewed.asks ? "Waiting for approval…" : field === "totp" ? "Waiting for a TOTP code…" : "");
  waiting = true;
  mark();
  const { alias, saved_at } = viewed;
  const { result, error } = await askSecret({ op, alias, field, saved_at, replaced_at });
  if (own !== opened) return;
  waiting = false;
  mark();
  say("");
  if (error) {
    fail(error.message);
    reveal();
  }
  return result;
}

// A secret: that it is there, and "Show" and "Copy" where they are possible. A
// passkey has neither. With replaced, it is the previous password of that time,
// and "more" are its further buttons.
function secret(
  viewed: Viewed,
  name: string,
  label: string | Node,
  command: boolean,
  replaced?: string,
  more: HTMLButtonElement[] = [],
) {
  // A code is six long, as most are.
  const masked = command ? "From a command" : name === "totp" ? "••••••" : "••••••••";
  let what = name === "password" ? "password" : name === "totp" ? "TOTP code" : spelled(name);
  if (replaced) what = `password replaced ${when(replaced)}`;
  const can = name === "passkey" ? [] : viewed.may;
  const named = element("span", "");
  const left = element("span", "", { className: "left" });
  named.append(label, left);
  const buttons: HTMLButtonElement[] = [];
  const show = action("Show", what);
  if (can.includes("show")) buttons.push(show);
  if (can.includes("copy")) {
    const button = action("Copy", what);
    const done = copied(button);
    button.onclick = async () => {
      if (await asked("copy", viewed, name, replaced)) done();
    };
    buttons.push(button);
  }
  const row = item(named, [masked], [...buttons, ...more], !!replaced);
  const place = row.querySelector("dd")!;

  let timer: number | undefined; // while the value is shown
  const hide = () => {
    clearInterval(timer);
    timer = undefined;
    place.className = "";
    place.replaceChildren(masked);
    left.textContent = "";
    becomes(show, "Show", `Show ${what}`);
    mark();
  };
  hiders.push(hide);
  show.onclick = async () => {
    if (timer !== undefined) return hide();
    const result = await asked("show", viewed, name, replaced);
    // Nothing is put behind a line that was closed while the person was asked.
    if (!result || row.closest("details:not([open])")) return;
    const ends = result.expires_at ? Date.parse(result.expires_at) : undefined;
    const until = Math.min(Date.now() + SHOWN_FOR, ends ?? Infinity);
    place.className = "shown";
    if (ends === undefined) place.replaceChildren(whole(result.value));
    else {
      // In two halves, which the style keeps apart: a selection takes no space.
      const half = Math.ceil(result.value.length / 2);
      place.replaceChildren(
        element("span", result.value.slice(0, half)),
        element("span", result.value.slice(half)),
      );
    }
    becomes(show, "Hide", `Hide ${what}`);
    mark();
    // By the clock, which a computer that slept does not lose.
    const tick = () => {
      if (Date.now() >= until) hide();
      else if (ends !== undefined) left.textContent = `${Math.ceil((ends - Date.now()) / 1000)}s`;
    };
    timer = setInterval(tick, 250);
    tick();
  };
  return row;
}

// The time of day, or the year where that is not this one.
function when(time: string): string {
  const date = new Date(time);
  return date.toLocaleString(undefined, {
    month: "short",
    day: "numeric",
    ...(date.getFullYear() === new Date().getFullYear()
      ? { hour: "2-digit", minute: "2-digit" }
      : { year: "numeric" }),
  });
}

// Makes the previous password the password, and shows the account as it is then.
async function use(viewed: Viewed, replaced_at: string, ways: Ways): Promise<void> {
  const own = opened;
  const { alias, saved_at } = viewed;
  hideAll();
  say("Waiting for approval…");
  waiting = true;
  mark();
  const { error } = await send({ op: "use", account: { alias, saved_at, replaced_at } });
  if (own !== opened) return;
  waiting = false;
  mark();
  say("");
  if (!error) return openAccount(alias, ways, "Old password restored");
  fail(error.message);
  reveal();
  await send({ op: "seen" });
}

// Has acred make a new password, save it, and fill it with the old one into the
// page that changes it.
async function change(viewed: Viewed, ways: Ways): Promise<void> {
  const own = opened;
  const { alias, saved_at } = viewed;
  hideAll();
  say("Waiting for approval…");
  waiting = true;
  mark();
  const account = { alias, saved_at };
  const replaced_at = viewed.previous?.[0];
  const { error } = await send({ op: "change", account, replaced_at, ...where() });
  // A fill leaves the keyboard to the page.
  if (!error) return window.close();
  if (own !== opened) return;
  waiting = false;
  mark();
  say("");
  // Saved, and not filled: the list says so, and what can be done.
  if (error.details?.saved && ways.back) {
    leave();
    ways.back();
    return;
  }
  fail(error.message);
  reveal();
  await send({ op: "seen" });
}

// The previous passwords, closed until opened.
function previous(viewed: Viewed, ways: Ways): HTMLDivElement {
  const list = element("div", "");
  // One used again would drop the command that prints the password, for good.
  const command = viewed.fields.some((field) => field.name === "password" && field.command);
  for (const replaced of viewed.previous!) {
    const again = element("button", "Use again", {
      ariaLabel: `Use again password replaced ${when(replaced)}`,
    });
    again.onclick = () => void use(viewed, replaced, ways);
    const more = command ? [] : [again];
    list.append(secret(viewed, "password", when(replaced), false, replaced, more));
  }
  const closed = element("details", "");
  closed.append(element("summary", "Previous passwords"), list);
  // What is shown does not stay behind a closed line.
  closed.ontoggle = () => {
    if (closed.open) return;
    list.querySelectorAll<HTMLElement>("[data-does=Hide]").forEach((button) => button.click());
  };
  const under = element("dd", "");
  under.append(closed);
  const row = element("div", "", { className: "previous" });
  row.append(under);
  return row;
}

function shown(viewed: Viewed, ways: Ways): HTMLElement[] {
  const rows = viewed.fields.map(({ name, value = "", secret: hidden, command }) => {
    const label = Object.hasOwn(LABELS, name) ? LABELS[name]! : isolated(name);
    if (hidden) return secret(viewed, name, label, !!command);
    if (command) return item(label, ["From a command"]);
    const what = name === "username" ? "username" : spelled(name);
    return item(label, [isolated(value)], [copy(what, value)]);
  });
  if (viewed.previous?.length) {
    // Under the password, or where it would be.
    const at = viewed.fields.findLastIndex(
      ({ name }) => name === "username" || name === "password",
    );
    rows.splice(at + 1, 0, previous(viewed, ways));
  }
  const page = webURL(viewed.opens);
  return [
    ...rows,
    item("Sites", viewed.origins.map(isolated)),
    ...(page && page.pathname !== "/" ? [item("Page", [isolated(viewed.opens!)])] : []),
  ];
}

function leave(): void {
  opened++;
  hideAll();
  hiders = [];
  waiting = false;
  $("account").hidden = true;
}

// Offers to open the account's page, and to sign in there where the site is
// allowed. A click gives access to the tab it is on alone, so elsewhere the
// person signs in from the tab that was opened.
async function offerPage({ alias, opens }: Viewed): Promise<void> {
  if (!opens) return;
  openPage.textContent = (await granted(opens)) ? "Open and sign in" : "Open site";
  openPage.onclick = async (event) => {
    // The second click of a double click on the row that opened this.
    if (event.detail > 1) return;
    say("");
    openPage.disabled = true;
    const { error } = await send({ op: "open", alias, url: opens, window: from });
    if (!error) return window.close();
    openPage.disabled = false;
    fail(error.message);
    reveal();
  };
}

// Says that the account is not for the page, and offers to add its site.
function offer(viewed: Viewed, { site, origin }: Away, edit: Ways["edit"]): void {
  $("away-site").replaceChildren(isolated(site));
  addSite.hidden = !origin;
  addSite.disabled = false;
  addSite.onclick = (event) => {
    // The second click of a double click on the row that opened this.
    if (event.detail > 1) return;
    leave();
    edit(viewed, origin);
  };
  $("away").hidden = false;
}

// done says what was just done to the account.
export async function openAccount(alias: string, ways: Ways, done = ""): Promise<void> {
  leave();
  const own = opened;
  $("account-name").replaceChildren(isolated(alias));
  values.replaceChildren();
  $("away").hidden = true;
  openPage.hidden = changePassword.hidden = true;
  openPage.disabled = false;
  changePassword.disabled = false;
  $("form").hidden = true;
  $("account").hidden = false;
  say("");
  close.disabled = apart.disabled = false;
  close.onclick = () => {
    leave();
    ways.back();
  };
  apart.onclick = () => void openWindow([["account", alias]]);
  edit.disabled = true;
  const { result, error } = await send({ op: "view", alias });
  const away = await ways.away;
  const fits = await ways.fits;
  if (result) await offerPage(result);
  if (own !== opened) return;
  if (error) {
    fail(error.message);
    close.focus();
    return;
  }
  values.replaceChildren(...shown(result, ways));
  openPage.hidden = !result.opens;
  // On the account's own site, its row in the list is the way to sign in.
  openPage.classList.toggle("main", !fits);
  if (away) offer(result, away, ways.edit);
  // A password that a command prints is changed where the command reads it.
  changePassword.hidden =
    !fits || !result.fields.some(({ name, command }) => name === "password" && !command);
  changePassword.onclick = () => void change(result, ways);
  say(done);
  edit.disabled = false;
  edit.onclick = () => {
    leave();
    ways.edit(result);
  };
  if (ways.now) edit.click();
  else {
    const first = values.querySelector<HTMLElement>("[data-does=Copy]");
    // What can be done with an account of another site comes first.
    const open = fits || openPage.hidden ? undefined : openPage;
    (open ?? first ?? values.querySelector("button") ?? edit).focus();
  }
}
