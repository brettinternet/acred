// The accounts of the site in the active tab, to fill or to change.
let site; // the URL of the tab, if it is a web page

const rows = () => [...$("accounts").querySelectorAll("button:first-child")];
const row = (alias) => rows().find((button) => button.querySelector("b").textContent === alias);

// Opens the form on an account, or on a new one with a name that is free.
function edit(account) {
  const fields = new URLSearchParams();
  if (account) {
    fields.set("replace", account.alias);
    for (const origin of account.origins) fields.append("site", origin);
  } else {
    if (!row(site.hostname)) fields.set("name", site.hostname);
    fields.set("site", site.origin);
  }
  openForm(fields, (changed) => {
    if (changed) $("accounts").ariaBusy = "true"; // not the list as it was
    load();
  });
}

// What keeps the accounts from being listed takes their place, until it is gone.
function stuck(error) {
  $("stuck").hidden = !error;
  if (!error) return;
  $("accounts").hidden = $("empty").hidden = $("add").hidden = true;
  fail(error, $("reason"));
  $("retry").focus();
}

async function list() {
  const { result, error } = await send({ op: "list" });
  $("accounts").ariaBusy = null;
  stuck(error);
  if (error) return;
  $("accounts").hidden = !result.accounts.length;
  $("accounts").replaceChildren(
    ...result.accounts.map((account) => {
      const { alias, username, totp } = account;
      const named = element("span", "");
      named.append(element("b", alias));
      if (username && username !== alias)
        named.append(element("span", username, { className: "quiet", title: username }));
      const fill = element("button", "");
      fill.append(named, element("small", totp ? "TOTP" : ""));
      fill.onclick = async () => {
        say("");
        await send({ op: "fill", alias });
        await follow({ op: "fill", alias });
      };
      const more = element("button", "⋯", { ariaLabel: `Change ${alias}`, title: "Change" });
      more.onclick = () => edit(account);
      const item = element("li", "");
      item.append(fill, more);
      return item;
    }),
  );
  const none = !result.accounts.length;
  $("empty").hidden = !none;
  $("add").hidden = none;
  (none ? $("first") : rows()[0]).focus();
}

const disable = (running) => {
  for (const button of document.querySelectorAll("#accounts button, #add, #first")) {
    button.disabled = running;
  }
};

async function showFailure(failure) {
  fail(failure);
  row(failure.alias)?.focus();
  await send({ op: "seen" });
}

// Shows what runs until it ends. A fill that succeeds closes the popup, which
// gives the keyboard back to the page.
async function follow({ op, alias }) {
  const filled = op === "fill" && row(alias);
  const note = filled && filled.lastChild.textContent;
  disable(true);
  if (filled) {
    filled.ariaBusy = true;
    filled.lastChild.textContent = "Filling…";
  } else say(op === "fill" ? "Filling…" : "Waiting for approval…");
  let now;
  do {
    await new Promise((resolve) => setTimeout(resolve, 100));
    now = await send({ op: "state" });
  } while (now.running);
  if (op === "fill" && !now.failure) {
    window.close();
    return;
  }
  disable(false);
  if (filled) {
    filled.ariaBusy = null;
    filled.lastChild.textContent = note;
  }
  say("");
  if (op !== "fill") await list();
  if (now.failure) await showFailure(now.failure);
}

async function load() {
  say("");
  $("retry").disabled = true;
  const { connected, error, missing, running, failure } = await send({ op: "state" });
  $("retry").disabled = false;
  $("setup").hidden = !missing;
  document.querySelector("footer").hidden = missing;
  $("nowhere").hidden = !connected || !!site;
  if (missing) $("site").textContent = "Set up acred";
  else if (!connected) stuck({ message: `Not connected: ${error || "no answer"}`, code: "" });
  if (!connected) return;
  if (site) await list();
  else stuck();
  if (running) await follow(running);
  else if (failure) await showFailure(failure);
}

// The focus ring is for who uses the keyboard.
addEventListener("keydown", () => document.documentElement.classList.add("keys"), { once: true });

$("accounts").onkeydown = (event) => {
  const step = { ArrowDown: 1, ArrowUp: -1 }[event.key];
  if (!step) return;
  event.preventDefault();
  const item = document.activeElement.closest("li");
  const next = step > 0 ? item?.nextElementSibling : item?.previousElementSibling;
  next?.firstChild.focus();
};

$("add").onclick = $("first").onclick = () => edit();
$("settings").onclick = async () => {
  await chrome.runtime.openOptionsPage();
  window.close();
};
$("retry").onclick = load;

// The browser's access to the site, which agents need and the person's own fill
// does not.
async function access() {
  const origins = [`${site.origin}/*`];
  const show = async () => ($("allowed").checked = await chrome.permissions.contains({ origins }));
  $("allowed").onchange = async () => {
    // A permission is asked for during the click, so nothing is awaited first.
    const asked = $("allowed").checked
      ? chrome.permissions.request({ origins })
      : chrome.permissions.remove({ origins });
    await asked.catch(() => {}); // such as for access the browser will not take back
    await show();
  };
  await show();
  $("access").hidden = false;
}

(async () => {
  if (windowed) {
    document.body.className = "page";
    openForm(new URLSearchParams(location.hash.slice(1)), () => window.close());
    return;
  }
  // The click that opened this popup lets it read the tab's address.
  const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
  if (URL.canParse(tab?.url) && /^https?:$/.test(new URL(tab.url).protocol)) {
    site = new URL(tab.url);
    $("site").textContent = site.protocol === "https:" ? site.host : site.origin;
    await access();
  }
  await load();
})();
