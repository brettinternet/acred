// What an account holds, which the host tells without any stored secret. The
// username and the fields that are not secret are copied here, by the page.

import type { Viewed } from "./messages";
import { $, element, fail, isolated, say, send, spelled } from "./ui";

const LABELS: Record<string, string> = {
  username: "Username",
  password: "Password", // gitleaks:allow
  totp: "TOTP code",
  passkey: "Passkey",
};

// Where an account view goes. In a window there is no list to go back to, and
// the form takes its place at once.
export interface Ways {
  back?: () => void;
  edit: (viewed: Viewed) => void;
  now?: boolean; // the form at once, over a list to go back to
}

const edit = $<HTMLButtonElement>("edit");
const close = $<HTMLButtonElement>("close");

function copy(name: string, value: string): HTMLButtonElement {
  const button = element("button", "Copy", { ariaLabel: `Copy ${spelled(name)}` });
  let copied: number | undefined;
  button.onclick = async () => {
    say("");
    try {
      await navigator.clipboard.writeText(value);
    } catch {
      fail("the browser did not let acred copy this");
      return;
    }
    button.textContent = "Copied";
    clearTimeout(copied);
    copied = setTimeout(() => (button.textContent = "Copy"), 2000);
  };
  return button;
}

// One label with what is under it, and "Copy" beside a value that is here.
function item(label: string | Node, values: (string | Node)[], button?: HTMLButtonElement) {
  const row = element("div", "");
  const named = element("dt", "");
  named.append(label);
  row.append(named);
  for (const value of values) {
    const shown = element("dd", "");
    shown.append(value);
    row.append(shown);
  }
  if (button) row.append(button);
  return row;
}

function shown(viewed: Viewed): HTMLElement[] {
  const rows = viewed.fields.map(({ name, value = "", secret, command }) => {
    const label = Object.hasOwn(LABELS, name) ? LABELS[name]! : isolated(name);
    if (command) return item(label, ["From a command"]);
    // Of a secret only that it is there. A code is six long, as most are.
    if (secret) return item(label, [name === "totp" ? "••••••" : "••••••••"]);
    return item(label, [isolated(value)], copy(name === "username" ? "username" : name, value));
  });
  return [...rows, item("Sites", viewed.origins.map(isolated))];
}

let opened = 0; // so that a slow answer does not draw over a later one

export async function openAccount(alias: string, ways: Ways): Promise<void> {
  const own = ++opened;
  $("account-name").replaceChildren(isolated(alias));
  $("values").replaceChildren();
  $("form").hidden = true;
  $("account").hidden = false;
  say("");
  close.hidden = !ways.back;
  close.onclick = () => {
    opened++;
    $("account").hidden = true;
    ways.back!();
  };
  edit.disabled = true;
  const { result, error } = await send({ op: "view", alias });
  if (own !== opened) return;
  if (error) {
    fail(error.message);
    close.focus();
    return;
  }
  $("values").replaceChildren(...shown(result));
  edit.disabled = false;
  edit.onclick = () => {
    $("account").hidden = true;
    ways.edit(result);
  };
  if (!ways.back || ways.now) edit.click();
  else ($("values").querySelector("button") ?? edit).focus();
}
