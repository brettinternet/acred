// Text from accounts and errors goes in as textContent only, never as markup.
const $ = (id) => document.getElementById(id);
const send = (message) => chrome.runtime.sendMessage(message);

const element = (tag, text) => {
  const made = document.createElement(tag);
  made.textContent = text;
  return made;
};

const describe = ({ alias, result, error }) =>
  error
    ? `${error.code}: ${error.message}`
    : `${alias}: filled ${result.filled.join(", ")}, ${result.submitted ? "submitted" : "not submitted"}`;

const busy = (running) => {
  for (const button of $("accounts").querySelectorAll("button")) button.disabled = running;
};

// The connection, and the fill running or ended. Returns once none is running.
async function show() {
  for (;;) {
    const { name, connected, error, filling, outcome } = await send({});
    $("name").value ||= name;
    $("state").textContent = connected ? "" : `Not connected: ${error}`;
    busy(!!filling);
    if (filling) $("result").textContent = `Filling ${filling.alias || "this page"}…`;
    else if (outcome) $("result").textContent = describe(outcome);
    if (!filling) return connected;
    await new Promise((resolve) => setTimeout(resolve, 200));
  }
}

async function accounts() {
  const { result, error } = await send({ op: "list" });
  if (error) {
    $("result").textContent ||= describe({ error });
    return;
  }
  $("accounts").replaceChildren(
    ...result.accounts.map(({ alias, origins, totp }) => {
      const button = document.createElement("button");
      button.append(element("b", alias), element("small", origins.join(" ")));
      if (totp) button.append(element("small", "TOTP"));
      button.onclick = async () => {
        busy(true);
        await send({ op: "fill", alias });
        await show();
        button.focus(); // lost while it was disabled
      };
      const item = document.createElement("li");
      item.append(button);
      return item;
    }),
  );
  if (!result.accounts.length) $("accounts").replaceChildren(element("li", "No accounts"));
  $("accounts").querySelector("button")?.focus();
}

async function sites() {
  const { origins = [] } = await chrome.permissions.getAll();
  $("sites").replaceChildren(
    ...origins.map((origin) => {
      const remove = element("button", "Remove");
      remove.onclick = async () => {
        await chrome.permissions.remove({ origins: [origin] });
        await sites();
      };
      const item = document.createElement("li");
      item.append(element("span", origin.replace(/\/\*$/, "")), remove);
      return item;
    }),
  );
}

$("rename").onsubmit = async (event) => {
  event.preventDefault();
  await send({ name: $("name").value });
  await show();
};

(async () => {
  // The click that opened this popup lets it read the tab's address.
  const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
  const url = tab?.url && new URL(tab.url);
  if (url && /^https?:$/.test(url.protocol)) {
    $("allow").disabled = false;
    // A permission is asked for during the click, so nothing is awaited first.
    $("allow").onclick = async () => {
      await chrome.permissions.request({ origins: [`${url.protocol}//${url.host}/*`] });
      await sites();
    };
  }
  // A page of its own, since a popup closes when it loses focus, as it does to
  // a permission prompt and to a confirmation.
  $("edit").onclick = async () => {
    const site = url && /^https?:$/.test(url.protocol) ? url.origin : "";
    await chrome.tabs.create({ url: `account.html#${encodeURIComponent(site)}` });
    window.close();
  };
  await sites();
  // Listed after a fill that is running ends, which also leaves its result.
  if (await show()) await accounts();
})();
