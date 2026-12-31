// The form that saves, replaces, and removes an account through the worker and the
// host. It is a view of the popup, and not a page of its own, since a popup that
// navigates loses the keyboard. It reads no account back, keeps nothing, and
// empties what was typed as soon as it is sent.

import type { Replies, Request } from "./messages";
import { webURL } from "./origins";
import { $, fail, say, send } from "./ui";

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

// Only a window has an address that says what to open.
export const windowed = location.hash !== "";

let replaced: string | null; // the name of the account to replace, or null for a new one
let left: (changed: boolean) => void; // what to do once the person is done

// Opens on what the list knows of an account, its name and sites, or on a new one,
// with a name to offer unless that is taken.
export function openForm(given: URLSearchParams, done: (changed: boolean) => void): void {
  left = done;
  replaced = given.get("replace");
  alias.value = replaced ?? given.get("name") ?? "";
  origins.value = given.getAll("site").join("\n");
  $("title").textContent = replaced === null ? "Add account" : `Replace ${replaced}`;
  submit.textContent = replaced === null ? "Save" : "Replace";
  remove.textContent = "Remove account";
  $("named").hidden = replaced !== null;
  $("whole").hidden = remove.hidden = replaced === null;
  back.hidden = apart.hidden = windowed;
  $("list").hidden = true;
  $("form").hidden = false;
  say("");
  (alias.value ? username : alias).focus();
}

function leave(changed: boolean): void {
  form.reset();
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
// and leaves once it is made. The worker goes on with it if this page closes.
async function change(
  button: HTMLButtonElement,
  request: Extract<Request, { op: "save" | "remove" }>,
): Promise<void> {
  const label = button.textContent;
  const sent: Promise<Replies["save" | "remove"]> = send(request);
  username.value = password.value = totp.value = "";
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
  fail(error);
  username.focus();
  await send({ op: "seen" });
}

form.onsubmit = (event) => {
  event.preventDefault();
  origins.value = sites().join("\n");
  const account = {
    alias: alias.value,
    origins: sites(),
    username: username.value,
    password: password.value,
    totp: totp.value,
  };
  void change(submit, { op: "save", account });
};

// The first press asks, and the second removes. Going elsewhere takes it back.
let asked = false;
function ask(asking: boolean): void {
  asked = asking;
  remove.textContent = asking ? `Remove ${replaced}?` : "Remove account";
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
