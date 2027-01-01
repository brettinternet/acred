// What is rarely changed: the name that acred knows this browser by, and the sites
// that agents may use. And the import of another manager's export, whose file
// dialog would close the popup. Nothing here may log the file or keep it.

import type { Failure, Imported, Replies } from "./messages";
import { $, element, ended, fail, isolated, say, send } from "./ui";

const name = $<HTMLInputElement>("name");
const importButton = $<HTMLButtonElement>("import");
const chooser = $<HTMLInputElement>("file");
const label = importButton.textContent;

// In base64, and with the message around it, under the 8 MiB that acred reads of
// one: fromBrowserLimit in internal/extension.
const LARGEST = (6 << 20) - 1024;

// A rename would end the connection, and with it the import.
function waiting(running: boolean): void {
  importButton.disabled = name.disabled = running;
  importButton.textContent = running ? "Importing…" : label;
  // Said to a screen reader, which is not told of the button.
  say("");
  if (running) {
    const said = element("p", "Importing…", { className: "unseen" });
    document.querySelector("[role=status]")!.append(said);
    $("left").hidden = true;
  }
}

async function finished(imported?: Imported, failure?: Pick<Failure, "message">): Promise<void> {
  waiting(false);
  if (imported) show(imported);
  if (failure) fail(failure.message);
  importButton.focus();
}

// How the last import ended, if no settings page has shown it. Asking is how the
// worker learns that one has.
async function last(): Promise<Replies["import"] | undefined> {
  return (await send({ op: "outcome" })).result?.last;
}

function show({ added, here, skipped, left = [], more, columns }: Imported): void {
  const status = document.querySelector("[role=status]")!;
  status.append(
    element("p", `Added ${added}, already here ${here}, skipped ${skipped}.`),
    element(
      "p",
      "The file still holds every password in the clear. Delete it once you need nothing more from it.",
    ),
  );
  // Outside what is read out at once.
  const items = left.map(({ name, why }) => {
    const item = element("li", "");
    item.append(isolated(name), ": ", isolated(why));
    return item;
  });
  if (more) items.push(element("li", `and ${more} more`));
  if (columns) items.push(element("li", columns));
  $("left-list").replaceChildren(...items);
  $("left").hidden = !items.length;
}

// The file in base64, of which no name goes along.
const encoded = (file: File) =>
  new Promise<string>((resolve, reject) => {
    const reader = new FileReader();
    reader.onerror = () => reject(reader.error);
    // An empty file has no comma.
    reader.onload = () => {
      const url = reader.result as string;
      resolve(url.includes(",") ? url.slice(url.indexOf(",") + 1) : "");
    };
    reader.readAsDataURL(file);
  });

importButton.onclick = () => chooser.click();
chooser.onchange = async () => {
  const file = chooser.files?.[0];
  chooser.value = ""; // the page keeps no hold on it
  if (!file) return;
  say("");
  $("left").hidden = true;
  if (file.size > LARGEST) {
    fail("this file is too large for the extension; run acred import <file> in a terminal");
    return;
  }
  waiting(true);
  let sent;
  try {
    sent = send({ op: "import", file: { data: await encoded(file) } });
  } catch {
    // It changed or went since it was chosen.
    await finished(undefined, { message: "cannot read the file; choose it again" });
    return;
  }
  const { result, error } = await sent;
  await finished(result, error);
  await last(); // shown here
};

async function sites(): Promise<void> {
  const { origins = [] } = await chrome.permissions.getAll();
  $("access").hidden = !origins.length;
  $("sites").replaceChildren(
    ...origins.map((origin) => {
      const site = origin.replace(/\/\*$/, "");
      const remove = element("button", "Remove", { ariaLabel: `Remove ${site}` });
      remove.onclick = async () => {
        await chrome.permissions.remove({ origins: [origin] }).catch(() => {});
        await sites();
      };
      const item = element("li", "");
      item.append(element("span", site), remove);
      return item;
    }),
  );
}

// Enter in the only input is a change as well.
$("rename").onsubmit = (event) => event.preventDefault();
name.onchange = async () => {
  if (!name.reportValidity()) return;
  say("");
  const { connected, error } = await send({ op: "rename", name: name.value });
  if (connected) say("Saved");
  else fail(`Not connected: ${error || "no answer"}`);
};

void (async () => {
  await sites();
  const state = await send({ op: "state" });
  name.value = state.name;
  // One that was started before this page was opened, and one that ended while
  // none was open.
  if (state.running?.op === "import") {
    waiting(true);
    const { imported, failure } = await ended("");
    const kept = await last();
    await finished(kept?.result ?? imported, kept?.error ?? failure);
  } else {
    const kept = await last();
    if (kept) await finished(kept.result, kept.error);
  }
})();
