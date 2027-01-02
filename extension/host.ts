// The connection to the native host, which asks for pages, frames, open, call, and close,
// and is asked for what a person wants. Nothing here may log a message or keep
// one.

import type {
  Answer,
  ExtensionRequest,
  HostAnswer,
  HostRequest,
  PersonResults,
  WireError,
} from "./messages";

const HOST = "io.github.brettinternet.acred";
const PROTOCOL = 14;
const NAME = /^[a-z0-9][a-z0-9_-]{0,31}$/;

// Below what the host reads, past which it would end.
const REPLY_LIMIT = 4 << 20;

type Args<Op> = Extract<HostRequest, { op: Op }>["args"];

// What answers the host, and what ends with the connection.
export interface Operations {
  pages(args: Args<"pages">): Promise<unknown>;
  frames(args: Args<"frames">): Promise<unknown>;
  create(args: Args<"create">): Promise<unknown>;
  open(args: Args<"open">): Promise<unknown>;
  call(args: Args<"call">): Promise<unknown>;
  close(args: Args<"close">): unknown;
  dropped(): void;
}

// An error that the host is answered with as it is.
export class Refusal extends Error {
  constructor(
    readonly code: string,
    message: string,
    readonly details?: Record<string, unknown>,
  ) {
    super(message);
  }
}

// The answer to a request that the extension could not carry out.
export const unavailable = (message: string): { error: WireError } => ({
  error: { code: "browser_unavailable", message },
});

let operations: Operations;
let host: chrome.runtime.Port | undefined; // the native messaging port
let script = ""; // the digest the host was told
let connecting = false;
let state = { connected: false, error: "" };
let delay = 1000;
let retry: number | undefined;

// The request numbers are the extension's, apart from the host's: a message with
// an op is a request, one without an answer.
let asked = 1; // the hello is 1
const waiting = new Map<
  number,
  // fills says that a new password may be on its way to the page.
  { op: ExtensionRequest["op"]; fills: boolean; resolve: (answer: Answer<any>) => void }
>();

const brand = () => {
  const brands = (navigator.userAgentData?.brands ?? []).map((b) => b.brand);
  return ["Google Chrome", "Microsoft Edge", "Brave"].find((b) => brands.includes(b)) ?? "Chromium";
};

export async function instanceName(): Promise<string> {
  const { name } = await chrome.storage.local.get("name");
  return typeof name === "string" && name ? name : brand().split(" ").at(-1)!.toLowerCase();
}

// The digest of the exact bytes of page.js, which is injected as a file, and then
// of passkey.js. The worker holds the latter's function from when it was loaded,
// so one that the file no longer has gives no digest.
export async function scriptDigest(): Promise<string> {
  const [page, passkey] = await Promise.all(
    ["page.js", "passkey.js"].map(async (file) =>
      (await fetch(chrome.runtime.getURL(file))).text(),
    ),
  );
  if (!passkey!.includes(String(acredPasskey))) return "";
  const bytes = new TextEncoder().encode(page! + passkey!);
  const sum = await crypto.subtle.digest("SHA-256", bytes);
  return [...new Uint8Array(sum)].map((b) => b.toString(16).padStart(2, "0")).join("");
}

// The digest the host was told of.
export const toldDigest = () => script;

export function serve(by: Operations): void {
  operations = by;
  void connect();
}

// An open native port keeps the worker running.
export async function connect(): Promise<void> {
  // A host that refused the hello stays, to tell a terminal why, and is replaced:
  // acred may have been updated since.
  if ((host && !state.error) || connecting) return;
  connecting = true;
  try {
    clearTimeout(retry);
    retry = undefined;
    const refused = host;
    if (refused) drop();
    refused?.disconnect();
    const version = navigator.userAgent.match(/Chrome\/([0-9.]+)/)?.[1] ?? "0";
    const manifest = chrome.runtime.getManifest();
    const { installType } = await chrome.management.getSelf();
    const args = {
      protocol: PROTOCOL,
      script: (script = await scriptDigest()),
      name: await instanceName(),
      product: `${brand()}/${version}`,
      release: manifest.version_name ?? manifest.version,
      unpacked: installType === "development",
    };
    const port = chrome.runtime.connectNative(HOST);
    host = port;
    port.onMessage.addListener(
      (message) => void receive(port, message as HostRequest | HostAnswer),
    );
    port.onDisconnect.addListener(() => {
      const reason = chrome.runtime.lastError?.message;
      if (host !== port) return;
      drop();
      // A refusal of the hello says more than the host's exit that follows it.
      state = { connected: false, error: state.error || reason || "the host exited" };
      if (retry === undefined) later();
    });
    state = { connected: false, error: "" };
    port.postMessage({ id: 1, op: "hello", args } satisfies ExtensionRequest & { id: number });
  } finally {
    connecting = false;
  }
}

function later(): void {
  retry = setTimeout(connect, delay);
  delay = Math.min(delay * 2, 30000);
}

// A pending retry keeps its delay, however often this is called meanwhile.
export function wake(): void {
  if (retry === undefined) void connect();
}

function drop(): void {
  host = undefined;
  for (const { op, fills, resolve } of waiting.values()) {
    const left = ["save", "remove", "use", "change"].includes(op)
      ? "; the change may not have been made"
      : op === "import"
        ? "; import the file again for what was not added"
        : ["view", "show", "copy"].includes(op)
          ? ""
          : "; values may still be in the page";
    // Nothing says how far it got.
    const sent = fills
      ? "; the site may have the new password; look at the page before another try, which could lock the account"
      : "";
    resolve(unavailable(`the connection to acred was lost${left}${sent}`));
  }
  waiting.clear();
  operations.dropped();
}

async function receive(port: chrome.runtime.Port, message: HostRequest | HostAnswer) {
  if (!message.op) {
    const { id, result, error } = message;
    if (port !== host) return;
    if (id !== 1) {
      waiting.get(id)?.resolve(error ? { error } : { result });
      waiting.delete(id);
      return;
    }
    // The answer to the hello.
    state = { connected: !error, error: error?.message ?? "" };
    if (error) later();
    else delay = 1000;
    return;
  }
  const { id } = message;
  let reply: { id: number; result?: unknown; error?: WireError };
  try {
    reply = { id, result: await perform(message) };
  } catch (e) {
    reply =
      e instanceof Refusal
        ? { id, error: { code: e.code, message: e.message, details: e.details } }
        : { id, ...unavailable("the extension failed") };
  }
  if (!id || port !== host) return;
  // One page's answer must not take the other realms' host down with it.
  if (new TextEncoder().encode(JSON.stringify(reply)).length > REPLY_LIMIT) {
    reply = { id, ...unavailable("the answer is too long") };
  }
  port.postMessage(reply);
}

async function perform(request: HostRequest): Promise<unknown> {
  switch (request.op) {
    case "pages":
      return operations.pages(request.args);
    case "frames":
      return operations.frames(request.args);
    case "create":
      return operations.create(request.args);
    case "open":
      return operations.open(request.args);
    case "call":
      return operations.call(request.args);
    case "close":
      return operations.close(request.args);
    default:
      throw new Refusal("browser_unavailable", "the extension has no such operation");
  }
}

// Gives the host a moment to answer the hello.
async function settled(): Promise<void> {
  await connect();
  for (let i = 0; i < 20 && !state.connected && !state.error; i++) {
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
}

export async function connection() {
  await settled();
  return state;
}

export async function ask<Op extends keyof PersonResults>(
  op: Op,
  args: Extract<ExtensionRequest, { op: Op }>["args"],
): Promise<Answer<PersonResults[Op]>> {
  try {
    await settled();
  } catch {
    return unavailable("the extension failed before it asked acred");
  }
  if (!state.connected) {
    return unavailable(`acred is not connected: ${state.error || "no answer"}`);
  }
  // A save fills only a password that is made, and only into a tab.
  const saved = args as { tab?: string; generate_password?: boolean } | undefined;
  const fills = op === "change" || op === "refill" || (!!saved?.tab && !!saved.generate_password);
  return new Promise((resolve) => {
    const id = ++asked;
    waiting.set(id, { op, fills, resolve });
    try {
      host!.postMessage({ id, op, args });
    } catch {
      // A port that closed and has not said so yet: this was never asked.
      waiting.delete(id);
      resolve(unavailable("the connection to acred was lost before it was asked"));
      drop();
    }
  });
}

// Reconnects under another name, if it is one.
export async function rename(name: string): Promise<void> {
  if (!NAME.test(name)) return;
  await chrome.storage.local.set({ name });
  const old = host;
  drop();
  old?.disconnect();
  delay = 1000;
}
