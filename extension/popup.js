const $ = (id) => document.getElementById(id);

function show({ name, connected, error }) {
  $("name").value = name;
  $("state").textContent = connected ? "Connected" : `Not connected: ${error}`;
}

async function sites() {
  const { origins = [] } = await chrome.permissions.getAll();
  $("sites").replaceChildren(
    ...origins.map((origin) => {
      const item = document.createElement("li");
      const site = document.createElement("span");
      site.textContent = origin.replace(/\/\*$/, "");
      const remove = document.createElement("button");
      remove.textContent = "Remove";
      remove.onclick = async () => {
        await chrome.permissions.remove({ origins: [origin] });
        await sites();
      };
      item.append(site, remove);
      return item;
    }),
  );
}

$("rename").onsubmit = async (event) => {
  event.preventDefault();
  show(await chrome.runtime.sendMessage({ name: $("name").value }));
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
  await sites();
  show(await chrome.runtime.sendMessage({}));
})();
