// The form that saves, replaces, and removes an account through the worker and the
// host. It is a view of the popup, and not a page of its own, since a popup that
// navigates loses the keyboard. It reads no account back and keeps nothing: what
// was typed stays in its inputs until a change is made or the form is left.

import type { Account, Replies, Request } from "./messages";
import { webURL } from "./origins";
import { $, fail, isolated, reveal, say, send } from "./ui";

const form = $<HTMLFormElement>("save");
const { alias, origins, username, password, totp } = form.elements as HTMLFormControlsCollection & {
  alias: HTMLInputElement;
  origins: HTMLTextAreaElement;
  username: HTMLInputElement;
  password: HTMLInputElement;
  totp: HTMLInputElement;
};
const fieldset = form.querySelector("fieldset")!;
const submit = $<HTMLButtonElement>("submit");
const remove = $<HTMLButtonElement>("remove");
const back = $<HTMLButtonElement>("back");
const apart = $<HTMLButtonElement>("window");

const rows = $("fields");
const more = $<HTMLButtonElement>("more");

// A secret is masked until it is shown. "Show" is there only while there is
// something to show.
function mask(box: Element, shown = false): void {
  const input = box.querySelector<HTMLInputElement>(".value")!;
  const button = box.querySelector<HTMLButtonElement>(".show")!;
  const secret = box.querySelector<HTMLInputElement>(".secret")?.checked ?? true;
  shown &&= secret && !!input.value;
  input.type = secret && !shown ? "password" : "text";
  button.textContent = shown ? "Hide" : "Show";
  button.hidden = !secret || !input.value;
}

const maskAll = () => form.querySelectorAll(".shows").forEach((box) => mask(box));

form.addEventListener("input", ({ target }) => {
  const box = (target as Element).closest(".shows");
  if (box) mask(box, box.querySelector(".show")!.textContent === "Hide");
});

// An input of one line would take a line break as a space, and the secret would be
// another one without a word. The host, which refuses one, would never see it. A
// break at the very end is left for the browser to drop.
form.addEventListener("beforeinput", (event) => {
  const input = event.target as HTMLInputElement;
  const secret = input.closest(".shows")?.querySelector<HTMLInputElement>(".secret");
  if (!input.matches(".value") || secret?.checked === false) return;
  const text = event.data ?? event.dataTransfer?.getData("text/plain") ?? "";
  if (!/[\r\n]/.test(text.replace(/[\r\n]+$/, ""))) return;
  event.preventDefault();
  // The host's words for each.
  fail(
    input === password
      ? "a password has no control characters, such as a tab or a line break"
      : "a field value is 1 to 512 bytes, or 4096 for a secret one, with no control characters",
  );
  reveal();
});

form.addEventListener("click", ({ target }) => {
  const button = (target as Element).closest("button");
  if (button?.matches(".show")) mask(button.closest(".shows")!, button.textContent === "Show");
  if (button?.matches(".drop")) {
    button.closest(".added")!.remove();
    more.focus();
  }
});

let added = 0; // for the IDs that tie a row's labels to its inputs
more.onclick = () => {
  const row = $<HTMLTemplateElement>("field").content.firstElementChild!.cloneNode(true) as Element;
  const [name, value] = row.querySelectorAll<HTMLInputElement>(".name, .value");
  const [named, valued] = row.querySelectorAll<HTMLLabelElement>("label:not(.check)");
  added += 1;
  named!.htmlFor = name!.id = `name-${added}`;
  valued!.htmlFor = value!.id = `value-${added}`;
  // Each button is called by what it does and the field's name, as typed.
  for (const button of row.querySelectorAll("button")) {
    button.id = `${button.classList[0]}-${added}`;
    button.setAttribute("aria-labelledby", `${button.id} ${name!.id}`);
  }
  rows.append(row);
  name!.focus();
};

// The further fields as the host takes them, or nothing once the person was told
// what is wrong with a row. The host judges names and values. An object holds a
// name once, so a second is refused here and not lost.
function further(): Pick<Account, "fields" | "secret_fields"> | undefined {
  const plain: [string, string][] = [];
  const secret: [string, string][] = [];
  const names = new Set<string>();
  for (const row of rows.children) {
    const name = row.querySelector<HTMLInputElement>(".name")!;
    const value = row.querySelector<HTMLInputElement>(".value")!;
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
    const list = row.querySelector<HTMLInputElement>(".secret")!.checked ? secret : plain;
    list.push([name.value, value.value]);
  }
  // Which makes a property of every name, "__proto__" too.
  return { fields: Object.fromEntries(plain), secret_fields: Object.fromEntries(secret) };
}

// Only a window has an address that says what to open.
export const windowed = location.hash !== "";

const other = $<HTMLButtonElement>("other");

// An account of the same website has the typed username: the button that sent the
// form saves a second one, and the other changes that one in its place.
let same: { alias: string; origins: string[] } | undefined;

function offer(found?: typeof same): void {
  same = found;
  other.hidden = !same;
  if (same) other.replaceChildren("Replace ", isolated(same.alias));
  if (replaced === null) submit.textContent = same ? "Save anyway" : "Save";
}

let replaced: string | null; // the name of the account to replace, or null for a new one
let left: (changed: boolean) => void; // what to do once the person is done

// Turns the form to the account to replace, with what is typed.
function replace(name: string | null): void {
  replaced = name;
  if (replaced === null) $("title").textContent = "Add account";
  else $("title").replaceChildren("Replace ", isolated(replaced));
  submit.textContent = replaced === null ? "Save" : "Replace";
  remove.textContent = "Remove account";
  $("named").hidden = replaced !== null;
  $("whole").hidden = remove.hidden = replaced === null;
}

// Opens on what the list knows of an account, its name and sites, or on a new one,
// with a name to offer unless that is taken.
export function openForm(given: URLSearchParams, done: (changed: boolean) => void): void {
  left = done;
  replace(given.get("replace"));
  offer();
  alias.value = replaced ?? given.get("name") ?? "";
  origins.value = given.getAll("site").join("\n");
  back.hidden = apart.hidden = windowed;
  $("list").hidden = true;
  $("form").hidden = false;
  say("");
  (alias.value ? username : alias).focus();
}

function leave(changed: boolean): void {
  form.reset();
  rows.replaceChildren();
  maskAll();
  $("form").hidden = true;
  $("list").hidden = false;
  left(changed);
}
back.onclick = () => leave(false);

// A web address as the origin that is saved of it. What is not one, such as a
// wildcard, is left for the host to judge.
function exact(site: string): string {
  const url = site.includes("*") ? null : webURL(site);
  return url && !url.username && !url.password ? url.origin : site;
}

const sites = () => origins.value.split(/\s+/).filter(Boolean).map(exact);

// Shown as it will be saved.
origins.onchange = () => (origins.value = sites().join("\n"));

// A popup closes when it loses the focus, as when the person leaves to copy
// something, and a window does not. The name and the sites go there, and never
// what else was typed. It opens where the popup is.
apart.onclick = async () => {
  const fields = new URLSearchParams([
    [replaced === null ? "name" : "replace", alias.value],
    ...sites().map((site): [string, string] => ["site", site]),
  ]);
  await chrome.windows.create({
    url: `popup.html#${fields}`,
    type: "popup",
    width: 400,
    height: 600,
    left: Math.round(screenX),
    top: Math.round(screenY),
  });
  window.close();
};

const busy = (running: boolean) => {
  fieldset.disabled = back.disabled = apart.disabled = running;
};

// Sends one change, whose button says that the host may be waiting for the person,
// and leaves once it is made. One that is not leaves the form as it was. The
// worker goes on with it if this page closes.
async function change(
  button: HTMLButtonElement,
  request: Extract<Request, { op: "save" | "remove" }>,
): Promise<void> {
  const label = button.textContent;
  const sent: Promise<Replies["save" | "remove"]> = send(request);
  maskAll();
  say("");
  busy(true);
  button.textContent = "Waiting for approval…";
  const { error } = await sent;
  button.textContent = label;
  busy(false);
  if (!error) {
    leave(true);
    return;
  }
  fail(error.message);
  if (error.code === "duplicate_account") offer(error.details as typeof same);
  button.focus(); // what was typed is still there, so from where it was sent
  reveal(other.hidden ? undefined : other);
  await send({ op: "seen" });
}

// What was typed may no longer have the same username, or be for the same site.
for (const input of [alias, origins, username]) input.addEventListener("input", () => offer());

other.onclick = () => {
  const found = same!;
  offer();
  replace(found.alias);
  alias.value = found.alias;
  // It keeps its sites, and gets the ones typed.
  origins.value = [...new Set([...found.origins, ...sites()])].join("\n");
  say("");
  submit.focus();
};

form.onsubmit = (event) => {
  event.preventDefault();
  origins.value = sites().join("\n");
  const fields = further();
  if (!fields) return;
  const account = {
    alias: alias.value,
    origins: sites(),
    username: username.value,
    password: password.value,
    totp: totp.value,
    ...fields,
    ...(same && { anyway: true }),
  };
  void change(submit, { op: "save", account });
};

// The first press asks, and the second removes. Going elsewhere takes it back.
let asked = false;
function ask(asking: boolean): void {
  asked = asking;
  if (asking) remove.replaceChildren("Remove ", isolated(replaced!), "?");
  else remove.textContent = "Remove account";
}
remove.onclick = () => {
  if (!asked) {
    ask(true);
    return;
  }
  ask(false);
  void change(remove, { op: "remove", account: { alias: replaced! } });
};
remove.onblur = () => {
  if (asked) ask(false);
};
