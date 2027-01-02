// What the extension's pages share. Text from accounts, sites, and errors goes in
// as text only, never as markup, and with nothing of a name left unseen.

import {
  PROGRESS,
  REVEAL,
  type Answer,
  type PersonResults,
  type Progress,
  type Replies,
  type Request,
  type Reveal,
  type Status,
} from "./messages";

export const $ = <T extends HTMLElement = HTMLElement>(id: string) =>
  document.getElementById(id) as T;

// Only a window that "Open in window" opened has an address, which says what to
// show and which browser window the popup was on.
export const windowed = location.hash !== "";
export const given = new URLSearchParams(location.hash.slice(1));
export const from = Number(given.get("from")) || undefined;

// The origin of the page that the views are about, if the tab shows a website:
// a fill that they start is refused once the tab has left it. A window that is
// opened on a new account's form is given it.
let page = given.get("page") ?? undefined;
export const pageIs = (origin: string | undefined) => (page = origin);

// Where a fill goes that a view starts.
export const where = () => ({ window: from, page });

// A held Enter presses nothing: the view or the window that it opened has the
// focus next, and would fill, copy, or save what the person did not choose.
addEventListener(
  "keydown",
  (event) => {
    if (event.key === "Enter" && event.repeat) event.preventDefault();
  },
  true,
);

// Opens a view in a window, which takes the popup's place and stays open when it
// loses the focus, as when the person leaves to copy something. Its address holds
// what is given here: names and sites, and never a value.
export async function openWindow(view: [string, string][]): Promise<void> {
  const fields = new URLSearchParams(view);
  fields.set("from", String((await chrome.windows.getCurrent()).id));
  await chrome.windows.create({
    url: `popup.html#${fields}`,
    type: "popup",
    width: 400,
    height: 600,
    left: Math.round(screenX),
    top: Math.round(screenY),
  });
  window.close();
}

// Asks the worker, which answers every request unless it stops meanwhile.
export async function send<R extends Request>(request: R): Promise<Replies[R["op"]]> {
  try {
    // A worker that stops while it has the request answers with nothing.
    const answer = await chrome.runtime.sendMessage(request);
    if (answer) return answer;
  } catch {} // and one that stops before the request reaches it, with this
  const message = "the extension stopped before it answered";
  if (request.op === "state" || request.op === "rename") {
    const stopped: Status = { name: "", connected: false, error: message, missing: false };
    return stopped as Replies[R["op"]];
  }
  // It may have asked acred before it stopped.
  const changes = ["save", "remove", "use", "change"].includes(request.op);
  const left = changes
    ? "; the change may not have been made"
    : request.op === "import"
      ? "; import the file again for what was not added"
      : "";
  const error = { code: "browser_unavailable", message: message + left };
  return { error } as Replies[R["op"]];
}

// Asks for one value over a port of its own, by which the worker knows if this
// page closed, and then drops the value.
export function askSecret<Op extends Reveal["op"]>(
  request: Reveal & { op: Op },
): Promise<Answer<PersonResults[Op]>> {
  return new Promise((resolve) => {
    const port = chrome.runtime.connect(undefined, { name: REVEAL });
    port.onMessage.addListener((answer) => {
      port.disconnect();
      resolve(answer as Answer<PersonResults[Op]>);
    });
    port.onDisconnect.addListener(() => {
      const message = "the extension stopped before it answered";
      resolve({ error: { code: "browser_unavailable", message } });
    });
    port.postMessage(request);
  });
}

// Waits until the worker says that nothing runs, and how the last of it failed.
export const ended = (alias: string) =>
  new Promise<Progress>((resolve) => {
    const port = chrome.runtime.connect(undefined, { name: PROGRESS });
    port.onMessage.addListener((message) => {
      const now = message as Progress;
      if (now.running) return;
      port.disconnect();
      resolve(now);
    });
    port.onDisconnect.addListener(() => {
      const message = "the extension stopped before it said how this ended";
      resolve({ failure: { alias, message } });
    });
  });

export const element = <Tag extends keyof HTMLElementTagNameMap>(
  tag: Tag,
  text: string,
  properties?: Partial<HTMLElementTagNameMap[Tag]>,
): HTMLElementTagNameMap[Tag] =>
  Object.assign(document.createElement(tag), { textContent: text }, properties);

// A character that would not be seen, or would move those beside it, as
// HidesCharacters in internal/vault counts them.
const HIDDEN = /([^\p{L}\p{M}\p{N}\p{P}\p{S}\p{Zs}])/gu;

const code = (hidden: string) =>
  `U+${hidden.codePointAt(0)!.toString(16).toUpperCase().padStart(4, "0")}`;

// Text to draw, with each hidden character as its code, highlighted as nothing
// that was typed is, and read in its own direction.
const visible = (text: string, hidden = HIDDEN) =>
  text.split(hidden).map((part, i) => (i % 2 ? element("mark", code(part), { dir: "ltr" }) : part));

// A value of several lines, as a key or recovery codes, draws its line breaks
// and tabs as they are, so that selecting it gives the value.
const HIDDEN_IN_VALUE = /(?![\t\n]|\r\n)([^\p{L}\p{M}\p{N}\p{P}\p{S}\p{Zs}])/gu;

// The same where only a string goes, as in a title or an accessible name.
export const spelled = (text: string) => text.replace(HIDDEN, (hidden) => `⟨${code(hidden)}⟩`);

// A name or a username, which never reorders what is beside it.
export function isolated(text: string): HTMLElement {
  return apart(visible(text));
}

// A value as it is, in its own direction.
export function whole(value: string): HTMLElement {
  return apart(visible(value, HIDDEN_IN_VALUE));
}

function apart(parts: (string | HTMLElement)[]): HTMLElement {
  const own = element("bdi", "");
  own.append(...parts);
  return own;
}

// One of the icons of popup.html.
export function icon(name: string): SVGSVGElement {
  const space = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(space, "svg");
  const use = document.createElementNS(space, "use");
  svg.ariaHidden = "true";
  use.setAttribute("href", `#i-${name}`);
  svg.append(use);
  return svg;
}

// Makes a button the icon of what it does now, which its tooltip says, and its
// name to a screen reader, with what it does that to.
export type Does = "Show" | "Hide" | "Copy" | "Copied";
export function becomes(button: HTMLButtonElement, does: Does, name: string = does): void {
  button.ariaLabel = name;
  if (button.dataset.does === does) return;
  button.dataset.does = button.title = does;
  button.replaceChildren(icon(does.toLowerCase()));
}

const result = () => document.querySelector<HTMLElement>("[role=status]:not([hidden] *)")!;

// A view keeps its size while it has something to say. The message lies over the
// end of what scrolls there, so nothing moves. A window has a size of its own.
function hold(place: HTMLElement, says: boolean): void {
  const view = place.closest<HTMLElement>("#list, #account, #form");
  if (!view || windowed) return;
  if (says) view.style.height ||= `${view.offsetHeight}px`;
  else view.style.height = "";
}

// Brings the focused control out from under a message, since focusing what
// already has the focus does not scroll, and has the next ones stop above it. What
// is also given comes into sight too, where there is room for both.
export function reveal(also?: HTMLElement): void {
  const place = result();
  place.parentElement!.style.scrollPaddingBottom = `${place.offsetHeight + 16}px`;
  for (const shown of [also, document.activeElement]) shown?.scrollIntoView({ block: "nearest" });
}

// Says something in the place for it, or nothing. What is seen elsewhere, as on a
// button, is said unseen, to a screen reader alone.
export function say(text: string, unseen = false): void {
  const place = result();
  hold(place, !!text && !unseen);
  place.className = unseen ? "unseen" : "";
  place.textContent = text;
}

// Says what went wrong, as a sentence, after the account's name where nothing else
// shows it. acred stays as it is written, and a message that ends in a path is
// left open, to be copied whole.
export function fail(message: string, place = result(), name = ""): void {
  // The lines and tabs of one, as of errors joined, read as spaces.
  let text = message.replace(/[\t\n\r]+/g, " ");
  if (!name && !text.startsWith("acred ")) text = text.charAt(0).toUpperCase() + text.slice(1);
  const end = /[.?!]$|\/\S*$/.test(text) ? "" : ".";
  if (place.role === "status") hold(place, true);
  place.className = "bad";
  const named = name ? [isolated(name), ": "] : [];
  // A message may repeat a name.
  place.replaceChildren(...named, ...visible(text), end);
}
