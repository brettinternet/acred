// page.js, which is injected before content.js into the same isolated world.
declare function acred(this: object, op: string, arg: unknown): unknown;

// passkey.js, which the worker loads to inject into a page's own world.
declare function acredPasskey(op: string, arg: unknown): unknown;
declare function importScripts(...urls: string[]): void;

// content.js defines it there, for the worker to call.
declare var acredOpen: ((name: string) => void) | undefined;

interface Navigator {
  readonly userAgentData?: { brands?: { brand: string }[] };
}
