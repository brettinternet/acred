// The form that adds, edits, and removes an account through the worker and the
// host. It is a view of the popup, and not a page of its own, since a popup that
// navigates loses the keyboard. It is given no stored secret: a saved one is
// eight bullets that are not its value, and what is left so is named to keep. A
// bullet is never sent in a value: see settle.
// It keeps nothing: what was typed stays in its inputs until a change is made or
// the form is left.

import type { Account, Agents, Match, Replies, Request, Viewed } from "./messages";
import { webURL } from "./origins";
import { codes, reads } from "./scan";
import {
  $,
  becomes,
  fail,
  from,
  icon,
  isolated,
  openWindow,
  reveal,
  say,
  send,
  where,
  windowed,
} from "./ui";

const form = $<HTMLFormElement>("save");
const { alias, username, password, totp, agents } = form.elements as HTMLFormControlsCollection & {
  alias: HTMLInputElement;
  username: HTMLInputElement;
  password: HTMLInputElement;
  totp: HTMLInputElement;
  agents: HTMLSelectElement;
};
const fieldset = form.querySelector("fieldset")!;
const submit = $<HTMLButtonElement>("submit");
const remove = $<HTMLButtonElement>("remove");
const back = $<HTMLButtonElement>("back");
const apart = $<HTMLButtonElement>("window");
const other = $<HTMLButtonElement>("other");
const generate = $<HTMLButtonElement>("generate");
const scan = $<HTMLButtonElement>("scan");

const sitesList = $("sites");
const saved = $("saved"); // the further fields that the account has
const rows = $("fields"); // those being added
const more = $<HTMLButtonElement>("more");
const another = $<HTMLButtonElement>("another");

const BULLET = "•";
const BULLETS = BULLET.repeat(8); // not a value, which the page never has

const clone = (id: string) =>
  $<HTMLTemplateElement>(id).content.firstElementChild!.cloneNode(true) as HTMLElement;

const valueOf = (box: Element) => box.querySelector<HTMLInputElement>(".value")!;

const isSecret = (box: Element) =>
  box.querySelector<HTMLInputElement>(".secret")?.checked ?? !box.hasAttribute("data-plain");

// The browser window whose active tab "Scan" pictures: the one the popup is on,
// also for a window that the popup opened.
const pictured = windowed ? from : chrome.windows.WINDOW_ID_CURRENT;
let scans = false; // whether there is such a window, and the browser reads QR codes

// Whether acred is to make the password, which the page never has.
let generating = false;

// Draws what belongs to a value: a secret is masked until it is shown, and "Show"
// is there only while there is something typed to show. A saved value that was
// emptied says so, and can be restored.
function draw(
  box: Element,
  shown = box.querySelector<HTMLElement>(".show")?.dataset.does === "Hide",
): void {
  const input = valueOf(box);
  const secret = isSecret(box);
  const typed = !!input.value && input.dataset.kept === undefined && !input.disabled;
  shown &&= secret && typed;
  // A value from a command is said in words.
  input.type = secret && !shown && !input.disabled ? "password" : "text";
  const show = box.querySelector<HTMLButtonElement>(".show");
  if (show) {
    becomes(show, shown ? "Hide" : "Show");
    show.hidden = !secret || !typed;
  }
  const removed = input.dataset.was !== undefined && !input.value;
  const made = input === password && generating && !input.value;
  input.placeholder = removed ? "Removed when saved" : made ? "Generated when saved" : "";
  const restore = box.querySelector<HTMLButtonElement>(".restore");
  if (restore) restore.hidden = !removed;
  if (box.contains(scan)) scan.hidden = !scans || input.disabled;
}

// A saved secret is kept only while its input holds exactly the bullets and was
// not touched. Some changes tell nothing before they are made, and some nothing
// at all, so this is asked at every input and again as the form is sent. Bullets
// beside anything else are neither the saved secret nor a new one: the input
// starts over, and the person is told. Returns false then.
function settle(box: Element): boolean {
  const input = valueOf(box);
  if (input.dataset.was !== BULLETS || !isSecret(box)) return true;
  if (input.dataset.kept !== undefined && input.value === BULLETS) return true;
  delete input.dataset.kept;
  if (!input.value.includes(BULLET)) return true;
  input.value = "";
  fail(`${BULLET} stands for what is saved; type the whole new value`);
  return false;
}

// Puts a stored value into its input: a secret as the bullets that stand for it,
// and one from a command as that, which stays.
function fill(box: Element, value: string, command = false): void {
  const input = valueOf(box);
  const secret = isSecret(box);
  input.disabled = command;
  delete input.dataset.was;
  delete input.dataset.kept;
  if (command) input.value = "From a command";
  else {
    input.value = secret ? BULLETS : value;
    // As the input holds it, which is without the line breaks of an old value.
    input.dataset.was = input.value;
    if (secret) input.dataset.kept = "";
  }
  draw(box, false);
}

// An input as it is for a value that is not stored.
function clear(box: Element): void {
  const input = valueOf(box);
  input.disabled = false;
  delete input.dataset.was;
  delete input.dataset.kept;
  input.value = "";
  draw(box, false);
}

const boxes = () => form.querySelectorAll(".shows");
const maskAll = () => boxes().forEach((box) => draw(box, false));

form.addEventListener("input", ({ target }) => {
  const box = (target as Element).closest(".shows");
  if (!box) return;
  // Typing takes the place of a generated password.
  if (target === password) generating = false;
  settle(box);
  draw(box);
});

// An input of one line would take a line break as a space, and the secret would be
// another one without a word. The host, which refuses one, would never see it. A
// break at the very end is left for the browser to drop. Returns false once the
// person was told that the input takes none of the text.
function takes(input: HTMLInputElement, box: Element, text: string): boolean {
  if (!isSecret(box) || !/[\r\n]/.test(text.replace(/[\r\n]+$/, ""))) return true;
  // The host's words for each.
  fail(
    input === password
      ? "a password has no control characters, such as a tab or a line break"
      : "a field value is 1 to 512 bytes, or 4096 for a secret one, with no control characters",
  );
  reveal();
  return false;
}

// The first change to a saved secret replaces the whole of it.
form.addEventListener("beforeinput", (event) => {
  const input = event.target as HTMLInputElement;
  const box = input.matches(".value") && input.closest(".shows");
  // Enter in an input of one line asks for a line break, and saves.
  if (!box || event.inputType === "insertLineBreak") return;
  if (!takes(input, box, event.data ?? event.dataTransfer?.getData("text/plain") ?? "")) {
    event.preventDefault();
    return;
  }
  if (input.dataset.kept === undefined) return;
  delete input.dataset.kept;
  input.value = "";
  draw(box); // a deletion of what is empty says nothing more
});

form.addEventListener("click", ({ target }) => {
  const button = (target as Element).closest("button");
  if (!button) return;
  const box = button.closest(".shows");
  if (button.matches(".show")) draw(box!, button.dataset.does === "Show");
  if (button.matches(".restore")) {
    const input = valueOf(box!);
    input.value = input.dataset.was!;
    if (isSecret(box!)) input.dataset.kept = "";
    draw(box!);
    input.focus();
    input.select();
  }
  if (button.matches(".drop")) {
    const row = button.closest(".added, .site, #saved > .shows")!;
    const next = row.matches(".site") ? another : more;
    row.remove();
    drawSites();
    offer();
    next.focus();
  }
});

// Each button of a field is called by what it does and the field's name, which
// for one being added is as typed.
function nameButtons(row: Element, name: Element): void {
  for (const button of row.querySelectorAll("button")) {
    button.id = `${button.classList[0]}-${added}`;
    button.setAttribute("aria-labelledby", `${button.id} ${name.id}`);
  }
}

let added = 0; // for the IDs that tie a row's labels to its inputs
function addField(): Element {
  const row = clone("field");
  const [name, value] = row.querySelectorAll<HTMLInputElement>(".name, .value");
  const [named, valued] = row.querySelectorAll<HTMLLabelElement>("label:not(.check)");
  added += 1;
  named!.htmlFor = name!.id = `name-${added}`;
  valued!.htmlFor = value!.id = `value-${added}`;
  nameButtons(row, name!);
  rows.append(row);
  return row;
}
generate.onclick = () => {
  generating = true;
  password.value = "";
  draw(password.closest(".shows")!);
  say("");
  password.focus(); // where what it says now is read out
};
more.onclick = () => addField().querySelector<HTMLInputElement>(".name")!.focus();

// A further field that the account has keeps its name and whether it is secret.
function savedField({ name, value = "", secret }: Viewed["fields"][number], command?: boolean) {
  const row = clone("saved-field");
  row.dataset.field = name;
  if (!secret) row.setAttribute("data-plain", "");
  const label = row.querySelector("label")!;
  added += 1;
  label.id = `name-${added}`;
  label.htmlFor = valueOf(row).id = `value-${added}`;
  label.replaceChildren(isolated(name));
  nameButtons(row, label);
  saved.append(row);
  fill(row, value, command);
}

// A web address as the origin that is saved of it, with its path where that is to
// stay. What is not one, such as a wildcard, is left for the host to judge.
function exact(site: string, paged = false): string {
  const url = site.includes("*") ? null : webURL(site);
  if (!url || url.username || url.password) return site;
  return paged && url.pathname !== "/" ? url.origin + url.pathname : url.origin;
}

// Whether a site stands for a website, of which the choice says how much it
// covers: https on its usual port, and no pattern, address, or this machine. The
// host knows the public suffixes, and refuses what else has none.
function wide(site: string): boolean {
  const url = site.includes("*") ? null : webURL(site);
  if (!url || url.protocol !== "https:" || url.port) return false;
  const host = url.hostname;
  return host.includes(".") && !/^[\d.]+$|^\[|\.localhost$/.test(host);
}

const siteRows = () => [...sitesList.children];
const siteOf = (row: Element) => row.querySelector("input")!;
const matchOf = (row: Element) => row.querySelector("select")!;

// Names each row, and shows what applies to it.
function drawSites(): void {
  siteRows().forEach((row, i, all) => {
    const name = all.length > 1 ? `Site ${i + 1}` : "Site";
    siteOf(row).ariaLabel = row.querySelector<HTMLElement>(".new")!.hidden ? name : `${name}, new`;
    siteOf(row).required = i === 0;
    matchOf(row).ariaLabel = `${name}: how much of the website`;
    matchOf(row).hidden = !wide(siteOf(row).value);
    const drop = row.querySelector<HTMLButtonElement>(".drop")!;
    drop.ariaLabel = `Remove ${name.toLowerCase()}`;
    drop.hidden = all.length === 1;
  });
}

function addSite(site: string, match: Match = "website"): HTMLElement {
  const row = clone("site-row");
  siteOf(row).value = site;
  matchOf(row).value = match;
  sitesList.append(row);
  drawSites();
  return row;
}
another.onclick = () => siteOf(addSite("")).focus();

// A site is shown as it will be saved, and several pasted at once get a row each.
// The first path is the page to open, which an account has one of.
function tidy(): string[] {
  for (const row of siteRows()) {
    const [first = "", ...others] = siteOf(row).value.split(/\s+/).filter(Boolean);
    siteOf(row).value = first;
    for (const site of others) addSite(site);
  }
  let page = "";
  for (const input of siteRows().map(siteOf)) {
    const site = exact(input.value, !page);
    if (site !== exact(site)) page = site;
    if (site !== input.value) input.value = site;
  }
  drawSites();
  return siteRows().flatMap((row) => siteOf(row).value || []);
}
sitesList.addEventListener("change", () => tidy());
sitesList.addEventListener("input", () => drawSites());

// What the host takes for the further fields and what stays, or nothing once the
// person was told what is wrong with a row. The host judges names and values. An
// object holds a name once, so a second is refused here and not lost.
function values():
  | Pick<Account, "username" | "password" | "totp" | "fields" | "secret_fields" | "keep">
  | undefined {
  const plain: [string, string][] = [];
  const secret: [string, string][] = [];
  const keep: string[] = [];
  const given: Record<string, string> = {};
  const names = new Set<string>();
  for (const box of boxes()) {
    // What was set with no event.
    if (!settle(box)) {
      draw(box);
      valueOf(box).focus();
      reveal();
      return;
    }
    const named = (box as HTMLElement).dataset.field;
    if (named === undefined) continue; // a field being added
    const input = valueOf(box);
    const builtin = !box.closest("#saved");
    // A value from a command, a secret left alone, and any value left as it was
    // stay as stored.
    if (input.disabled || input.dataset.kept !== undefined || input.value === input.dataset.was) {
      keep.push(named);
    } else if (input.value) {
      if (builtin) given[named] = input.value;
      else (isSecret(box) ? secret : plain).push([named, input.value]);
    } else continue;
    names.add(named);
  }
  for (const row of rows.children) {
    const name = row.querySelector<HTMLInputElement>(".name")!;
    const value = valueOf(row);
    const named = name.value.trim() !== "";
    if (!named && !value.value) continue;
    let message = "";
    if (!named || !value.value) message = "a field needs a name and a value";
    else if (names.has(name.value)) message = "two fields have the same name";
    if (message) {
      fail(message);
      (value.value ? name : value).focus();
      reveal();
      return;
    }
    names.add(name.value);
    (isSecret(row) ? secret : plain).push([name.value, value.value]);
  }
  // Which makes a property of every name, "__proto__" too.
  return {
    ...given,
    fields: Object.fromEntries(plain),
    secret_fields: Object.fromEntries(secret),
    ...(keep.length && { keep }),
  };
}

// An account of the same website has the typed username: the button that sent the
// form saves a second one, and the other changes that one in its place.
let same: { alias: string; origins: string[] } | undefined;

function offer(found?: typeof same): void {
  same = found;
  other.hidden = !same;
  if (same) other.replaceChildren("Update ", isolated(same.alias));
  submit.textContent = same ? "Save anyway" : "Save";
}

// What the form is on: an account to edit, as it was viewed, or a new one with a
// name and sites to offer. add is a site to add to the account, unsaved.
export type Given =
  { viewed: Viewed; add?: string } | { viewed?: undefined; name: string; sites: string[] };

let viewed: Viewed | undefined;
let adding: string | undefined; // the site that was added as the form opened
// What to do once the person is done: with the name of the account that was
// edited, "" after another change, and nothing where none was made.
let left: (saved?: string) => void;

function show(given: Given): void {
  viewed = given.viewed;
  adding = undefined;
  form.reset();
  generating = false;
  generate.hidden = !!viewed; // an account that exists has "Change password"
  rows.replaceChildren();
  saved.replaceChildren();
  sitesList.replaceChildren();
  for (const box of form.querySelectorAll("fieldset > .shows")) clear(box);
  if (viewed) $("title").replaceChildren("Edit ", isolated(viewed.alias));
  else $("title").textContent = "Add account";
  ask(false);
  remove.hidden = !viewed;
  offer();
  alias.value = given.viewed ? given.viewed.alias : given.name;
  const { page } = given.viewed ?? {};
  for (const site of given.viewed ? given.viewed.origins : given.sites)
    addSite(page && exact(page) === site ? page : site, given.viewed?.match?.[site]);
  // What was offered, and not typed.
  for (const input of siteRows().map(siteOf)) input.defaultValue = input.value;
  if (!sitesList.children.length) addSite("");
  if (!given.viewed) return;
  adding = given.add;
  // Marked, since an agent chose the account and a page the site.
  if (given.add && !given.viewed.origins.includes(given.add)) {
    addSite(given.add).querySelector<HTMLElement>(".new")!.hidden = false;
  }
  agents.value = given.viewed.agents;
  for (const field of given.viewed.fields) {
    // A passkey stays, whatever is kept.
    if (field.name === "passkey") continue;
    if (field.name === "username" || field.name === "password" || field.name === "totp") {
      fill(form.querySelector(`[data-field=${field.name}]`)!, field.value ?? "", field.command);
    } else savedField(field, field.command);
  }
}

// Whether the form is all that its window was opened on.
let lone = false;

// A form that is alone, as in a window opened on it, has nowhere to go back to.
export function openForm(given: Given, done: (saved?: string) => void, alone = false): void {
  left = done;
  lone = alone;
  show(given);
  back.hidden = alone;
  $("list").hidden = $("account").hidden = true;
  $("form").hidden = false;
  say("");
  (!alias.value || username.disabled ? alias : username).focus();
}

function leave(saved?: string): void {
  form.reset();
  rows.replaceChildren();
  $("saved").replaceChildren();
  for (const box of form.querySelectorAll("fieldset > .shows")) clear(box);
  $("form").hidden = true;
  left(saved);
}
back.onclick = () => leave();

apart.onclick = () => {
  const { page } = where();
  const site = (value: string): [string, string] => ["site", value];
  void openWindow(
    viewed
      ? [["account", viewed.alias], ["edit", ""], ...(adding ? [site(adding)] : [])]
      : // Not a site with a password in it, which the host would refuse.
        [
          ["name", alias.value],
          ...tidy()
            .filter((each) => !exact(each).includes("@"))
            .map(site),
          ...(page ? [["page", page] as [string, string]] : []),
        ],
  );
};

const busy = (running: boolean) => {
  for (const each of [fieldset, back, apart, remove, other, submit]) each.disabled = running;
};

// Puts the one TOTP QR code in view into the secret, as pasting it over the
// whole would. The form can be neither left nor sent meanwhile.
scan.onclick = async () => {
  say("");
  busy(true);
  const found = await codes(pictured!).catch(() => undefined);
  busy(false);
  const [uri, second] = found ?? [];
  const box = totp.closest(".shows")!;
  if (!uri || second) {
    // Nothing of what was read, nor of the browser's error, which may repeat it.
    if (!found) fail("acred cannot see the page; open acred on it again");
    else fail(uri ? "more than one QR code in view" : "no QR code in view");
    scan.focus();
    reveal();
  } else if (!takes(totp, box, uri)) {
    scan.focus();
  } else {
    delete totp.dataset.kept;
    totp.value = uri;
    const whole = settle(box);
    draw(box);
    (whole ? submit : totp).focus(); // where the person goes on
    reveal(totp);
  }
};

void reads().then((can) => {
  scans = can && pictured !== undefined;
  draw(totp.closest(".shows")!);
});

// A window that has the form alone becomes one of the list, which says what is
// to be said of what was saved.
function toList(): void {
  location.hash = String(new URLSearchParams({ list: "", from: String(where().window) }));
  location.reload();
}

// Sends one change, which the host may ask the person about, and leaves once it is
// made. One that is not leaves the form as it was. The worker goes on with it if
// this page closes.
async function change(
  button: HTMLButtonElement,
  request: Extract<Request, { op: "save" | "remove" }>,
): Promise<void> {
  const edited = request.op === "save" && request.account.replaces;
  const at = where();
  const sent: Promise<Replies["save" | "remove"]> = send({ ...request, ...at });
  maskAll();
  busy(true);
  say("Waiting for approval…");
  const { result, error } = await sent;
  say("");
  busy(false);
  if (!error) {
    // A fill leaves the keyboard to the page, as a fill of the list does.
    if ((result as { filled?: boolean }).filled) window.close();
    // A password was made for a page, which was not filled with it.
    else if (lone && request.op === "save" && request.account.generate_password && at.page) {
      toList();
    } else leave(edited ? (result as { alias: string }).alias : "");
    return;
  }
  // Saved, and not filled: the list says so, and what can be done.
  if (error.details?.saved) return lone ? toList() : leave("");
  fail(error.message);
  if (error.code === "duplicate_account") offer(error.details as typeof same);
  button.focus(); // what was typed is still there, so from where it was sent
  reveal();
  await send({ op: "seen" });
}

// What was typed may no longer have the same username, or be for the same site.
for (const input of [alias, username, sitesList]) input.addEventListener("input", () => offer());

// Turns the form to editing the account found, with what was typed over what it
// holds, and its sites with those typed.
other.onclick = async () => {
  const found = same!;
  busy(true);
  const { result, error } = await send({ op: "view", alias: found.alias });
  busy(false);
  if (error) {
    fail(error.message);
    other.focus();
    reveal();
    return;
  }
  const typed = [username, password, totp].map((input) => [input, input.value] as const);
  const added = [...rows.children];
  const wanted = siteRows().flatMap((row) => {
    const { value, defaultValue } = siteOf(row);
    return value
      ? [{ site: value, typed: value !== defaultValue, match: matchOf(row).value as Match }]
      : [];
  });
  rows.replaceChildren(); // out of the form, whose reset would empty them
  const setting = agents.value as Agents;
  show({ viewed: result });
  // As for a site: a choice that was made goes along, and "allow" is what a new
  // form offers.
  if (setting !== "allow") agents.value = setting;
  for (const [input, value] of typed) {
    if (!value || input.disabled) continue;
    delete input.dataset.kept;
    input.value = value;
    draw(input.closest(".shows")!);
  }
  for (const row of added) {
    const name = row.querySelector<HTMLInputElement>(".name")!.value;
    // The typed value takes the place of a saved one of its name.
    if (name) saved.querySelector(`[data-field="${CSS.escape(name)}"]`)?.remove();
    rows.append(row);
  }
  for (const { site, typed, match } of wanted) {
    const row = siteRows().find((each) => exact(siteOf(each).value) === exact(site));
    if (!row) {
      addSite(site, match);
      continue;
    }
    // A path that was only offered does not replace the page that is kept.
    const kept = siteOf(row).value !== exact(site);
    if (site !== exact(site) && (typed || !kept)) siteOf(row).value = site;
    // A choice that was made stays, and "website" is what a new form offers.
    if (match !== "website") matchOf(row).value = match;
  }
  tidy();
  say("");
  submit.focus();
};

form.onsubmit = (event) => {
  event.preventDefault();
  const addresses = tidy();
  const opens = addresses.find((site) => site !== exact(site));
  const typed = values();
  if (!typed) return;
  const match: [string, Match][] = siteRows()
    .filter((row) => !matchOf(row).hidden)
    .map((row) => [exact(siteOf(row).value), matchOf(row).value as Match]);
  if (
    match.some(([site, choice]) =>
      match.some(([other, another]) => other === site && another !== choice),
    )
  ) {
    fail("one site is given two choices");
    reveal();
    return;
  }
  const account: Account = {
    alias: alias.value,
    origins: addresses.map((site) => exact(site)),
    agents: agents.value as Agents,
    match: Object.fromEntries(match),
    ...typed,
    ...(generating && !typed.password && { generate_password: true }),
    ...(viewed && { replaces: { alias: viewed.alias, saved_at: viewed.saved_at } }),
    ...(same && { anyway: true }),
    ...(opens && { opens }),
  };
  void change(submit, { op: "save", account });
};

// The first press asks, and the second removes. Going elsewhere takes it back.
let asked = false;
function ask(asking: boolean): void {
  asked = asking;
  if (asking) remove.replaceChildren("Remove ", isolated(viewed!.alias), "?");
  else remove.replaceChildren(icon("remove"));
  // The question is its own name.
  remove.title = asking ? "" : "Remove account";
  remove.ariaLabel = asking ? null : remove.title;
}
remove.onclick = (event) => {
  // Not the second click of a double click, which would be the answer.
  if (event.detail > 1) return;
  if (!asked) {
    ask(true);
    return;
  }
  ask(false);
  void change(remove, { op: "remove", account: { alias: viewed!.alias } });
};
remove.onblur = () => {
  if (asked) ask(false);
};
