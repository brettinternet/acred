// What the extension's pages share. Text from accounts, sites, and errors goes in
// as textContent only, never as markup.

import type { Replies, Request, Status } from "./messages";

export const $ = <T extends HTMLElement = HTMLElement>(id: string) =>
  document.getElementById(id) as T;

// Asks the worker, which answers every request unless it stops meanwhile.
export async function send<R extends Request>(request: R): Promise<Replies[R["op"]]> {
  try {
    return await chrome.runtime.sendMessage(request);
  } catch {
    const message = "the extension stopped before it answered";
    const stopped: Status = { name: "", connected: false, error: message, missing: false };
    const failed =
      request.op === "state" || request.op === "rename"
        ? stopped
        : { error: { code: "browser_unavailable", message } };
    return failed as Replies[R["op"]];
  }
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
