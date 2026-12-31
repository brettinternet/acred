// What is rarely changed: the name that acred knows this browser by, and the sites
// that agents may use.

import { $, element, fail, say, send } from "./ui";

const name = $<HTMLInputElement>("name");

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
  else fail({ message: `Not connected: ${error || "no answer"}`, code: "" });
};

void (async () => {
  await sites();
  name.value = (await send({ op: "state" })).name;
})();
