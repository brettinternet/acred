// Saves and removes accounts through the worker and the host. It reads none
// back, keeps nothing, and empties what was typed as soon as it is sent. Text
// goes in as textContent only, never as markup.
const save = document.getElementById("save");
const remove = document.getElementById("remove");
const result = document.getElementById("result");

// The origin the popup was opened from, which the browser gave it. A hash that
// is not one offers no site.
let offered = "";
try {
  offered = decodeURIComponent(location.hash.slice(1));
} catch {}
save.elements.origins.value = offered;

// A web address as the origin that is saved of it. What is not one, such as a
// wildcard, is left for the host to judge.
function exact(site) {
  if (site.includes("*") || !URL.canParse(site)) return site;
  const url = new URL(site);
  return /^https?:$/.test(url.protocol) && !url.username && !url.password ? url.origin : site;
}

const sites = () => save.elements.origins.value.split(/\s+/).filter(Boolean).map(exact);

// Shown as it will be saved.
save.elements.origins.onchange = () => (save.elements.origins.value = sites().join("\n"));

// The site access of an account's origins. A match pattern without a port covers
// every port.
function patterns(origins) {
  return origins.flatMap((origin) => {
    const [, scheme, host] = origin.match(/^(https?):\/\/([^/@?#]+)$/) ?? [];
    return scheme ? [`${scheme}://${host.replace(/:\*$/, "")}/*`] : [];
  });
}

// The accounts of the offered site, to choose from.
async function accounts() {
  if (!offered) return;
  const answer = await chrome.runtime.sendMessage({ op: "list", url: offered });
  document
    .getElementById("accounts")
    .replaceChildren(...(answer.result?.accounts ?? []).map(({ alias }) => new Option(alias)));
}

const busy = (running) => {
  for (const fields of document.querySelectorAll("fieldset")) fields.disabled = running;
};

// Sends one change and shows how it ended. The host may be waiting for the
// person meanwhile.
async function change(message, done) {
  result.textContent = "Waiting for confirmation…";
  const { result: answer, error } = await message;
  result.textContent = error ? `${error.code}: ${error.message}` : done(answer);
  busy(false);
  if (!error) await accounts();
}

save.onsubmit = async (event) => {
  event.preventDefault();
  const origins = sites();
  save.elements.origins.value = origins.join("\n");
  // A permission is asked for during the click, so nothing is awaited first. It
  // is not needed to save, and a refusal of it can be made good in the popup.
  const asked = patterns(origins);
  const access = asked.length
    ? chrome.permissions.request({ origins: asked }).catch(() => false)
    : undefined;
  const { alias, username, password, totp } = save.elements;
  busy(true);
  result.textContent = "";
  await access;
  const account = {
    alias: alias.value,
    origins,
    username: username.value,
    password: password.value,
    totp: totp.value,
  };
  const sent = chrome.runtime.sendMessage({ op: "save", account });
  for (const input of [username, password, totp]) input.value = "";
  await change(sent, (saved) => `Saved ${saved.alias} for ${saved.origins.join(" ")}`);
};

remove.onsubmit = async (event) => {
  event.preventDefault();
  const account = { alias: remove.elements.alias.value };
  busy(true);
  await change(chrome.runtime.sendMessage({ op: "remove", account }), (removed) => {
    remove.reset();
    return `Removed ${removed.removed}`;
  });
};

accounts();
