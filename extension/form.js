// The form that saves, replaces, and removes an account through the worker and the
// host. It is a view of the popup, and not a page of its own, since a popup that
// navigates loses the keyboard. It reads no account back, keeps nothing, and
// empties what was typed as soon as it is sent.
const { alias, origins, username, password, totp } = $("save").elements;
const fieldset = $("save").querySelector("fieldset");

// Only a window has an address that says what to open.
const windowed = location.hash !== "";

let replaced; // the name of the account to replace, or null for a new one
let left; // what to do once the person is done, told whether anything changed

// Opens on what the list knows of an account, its name and sites, or on a new one,
// with a name to offer unless that is taken.
function openForm(given, done) {
  left = done;
  replaced = given.get("replace");
  alias.value = replaced ?? given.get("name") ?? "";
  origins.value = given.getAll("site").join("\n");
  $("title").textContent = replaced === null ? "Add account" : `Replace ${replaced}`;
  $("submit").textContent = replaced === null ? "Save" : "Replace";
  $("remove").textContent = "Remove account";
  $("named").hidden = replaced !== null;
  $("whole").hidden = $("remove").hidden = replaced === null;
  $("back").hidden = $("window").hidden = windowed;
  $("list").hidden = true;
  $("form").hidden = false;
  say("");
  (alias.value ? username : alias).focus();
}

function leave(changed) {
  $("save").reset();
  $("form").hidden = true;
  $("list").hidden = false;
  left(changed);
}
$("back").onclick = () => leave(false);

// A web address as the origin that is saved of it. What is not one, such as a
// wildcard, is left for the host to judge.
function exact(site) {
  if (site.includes("*") || !URL.canParse(site)) return site;
  const url = new URL(site);
  return /^https?:$/.test(url.protocol) && !url.username && !url.password ? url.origin : site;
}

const sites = () => origins.value.split(/\s+/).filter(Boolean).map(exact);

// Shown as it will be saved.
origins.onchange = () => (origins.value = sites().join("\n"));

// A popup closes when it loses the focus, as when the person leaves to copy
// something, and a window does not. The name and the sites go there, and never
// what else was typed. It opens where the popup is.
$("window").onclick = async () => {
  const fields = new URLSearchParams([
    [replaced === null ? "name" : "replace", alias.value],
    ...sites().map((site) => ["site", site]),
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

const busy = (running) => {
  fieldset.disabled = $("back").disabled = $("window").disabled = running;
};

// Sends one change, whose button says that the host may be waiting for the person,
// and leaves once it is made. The worker goes on with it if this page closes.
async function change(button, message) {
  const label = button.textContent;
  const sent = send(message);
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

$("save").onsubmit = (event) => {
  event.preventDefault();
  origins.value = sites().join("\n");
  const account = {
    alias: alias.value,
    origins: sites(),
    username: username.value,
    password: password.value,
    totp: totp.value,
  };
  change($("submit"), { op: "save", account });
};

// The first press asks, and the second removes. Going elsewhere takes it back.
let asked = false;
function ask(asking) {
  asked = asking;
  $("remove").textContent = asking ? `Remove ${replaced}?` : "Remove account";
}
$("remove").onclick = () => {
  if (!asked) {
    ask(true);
    return;
  }
  ask(false);
  change($("remove"), { op: "remove", account: { alias: replaced } });
};
$("remove").onblur = () => {
  if (asked) ask(false);
};
