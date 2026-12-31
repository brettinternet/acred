// What the extension's pages share. Text from accounts, sites, and errors goes in
// as textContent only, never as markup.
const $ = (id) => document.getElementById(id);
const send = (message) => chrome.runtime.sendMessage(message);

const element = (tag, text, properties) =>
  Object.assign(document.createElement(tag), { textContent: text }, properties);

const result = () => document.querySelector("[role=status]:not([hidden] *)");

// Says something in the place kept for it, or nothing.
function say(text) {
  result().className = "";
  result().textContent = text;
}

// Says what went wrong, with the code that acred gives it.
function fail({ alias, code, message }, place = result()) {
  place.className = "bad";
  place.replaceChildren(alias ? `${alias}: ${message} ` : `${message} `, element("small", code));
}
