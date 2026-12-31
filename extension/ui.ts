// What the extension's pages share. Text from accounts, sites, and errors goes in
// as textContent only, never as markup.

import type { Replies, Request, Status } from "./messages";

export const $ = <T extends HTMLElement = HTMLElement>(id: string) =>
  document.getElementById(id) as T;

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
  const changes = request.op === "save" || request.op === "remove";
  const left = changes ? "; the change may not have been made" : "";
  const error = { code: "browser_unavailable", message: message + left };
  return { error } as Replies[R["op"]];
}

export const element = <Tag extends keyof HTMLElementTagNameMap>(
  tag: Tag,
  text: string,
  properties?: Partial<HTMLElementTagNameMap[Tag]>,
): HTMLElementTagNameMap[Tag] =>
  Object.assign(document.createElement(tag), { textContent: text }, properties);

const result = () => document.querySelector<HTMLElement>("[role=status]:not([hidden] *)")!;

// Says something in the place kept for it, or nothing.
export function say(text: string): void {
  result().className = "";
  result().textContent = text;
}

// Says what went wrong, with the code that acred gives it.
export function fail(
  { alias, code, message }: { alias?: string; code: string; message: string },
  place = result(),
): void {
  place.className = "bad";
  place.replaceChildren(alias ? `${alias}: ${message} ` : `${message} `, element("small", code));
}
