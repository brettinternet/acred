// The worker answers the native host's operations: pages, create, open, call, and
// close. For the extension's own pages, the keyboard shortcut, and the
// right-click menu it also asks the host to list, view, fill, save, remove,
// import, use, show, and copy. It stores nothing but the instance's name, and
// nothing here may log a message or keep one: the arguments of a fill, a save,
// and an import, and the answer to a show, hold secrets.

import { connect, rename, serve, unavailable, wake } from "./host";
import { PROGRESS, REVEAL, type Replies, type Request } from "./messages";
import {
  BUSY,
  change,
  changePassword,
  fill,
  filling,
  list,
  open,
  outcome,
  reveal,
  seen,
  shortcut,
  status,
  view,
  watch,
} from "./person";
import { bind, operations } from "./realms";

// Whether a message is from the extension's own pages, and no web page or
// content script.
const own = (sender: chrome.runtime.MessageSender | undefined) =>
  sender?.id === chrome.runtime.id && !!sender.url?.startsWith(chrome.runtime.getURL(""));

// Whether it is from the settings page, which alone may import. A popup closes
// when the system's file dialog opens.
const fromSettings = (sender: chrome.runtime.MessageSender) =>
  sender.url?.split(/[?#]/)[0] === chrome.runtime.getURL("options.html");

const FAILED = "the extension failed";

async function answer(request: Request): Promise<Replies[Request["op"]]> {
  switch (request.op) {
    case "state":
      return status();
    case "seen":
      await seen();
      return { result: null };
    case "list":
      return list(request.window);
    case "view":
      return view(String(request.alias));
    case "fill":
      // Answered before it ends, which the progress port tells of.
      if (filling) {
        return BUSY;
      }
      void fill(String(request.alias), false, request.window, request.page);
      return { result: null };
    case "open":
      return open(String(request.alias), String(request.url), request.window);
    case "save":
      return change("save", request.account, request);
    case "remove":
      return change("remove", request.account);
    case "import": {
      const answered = change("import", request.file);
      request.file = undefined; // nothing of it is kept once it is sent
      return answered;
    }
    case "outcome":
      return outcome();
    case "use":
      return change("use", request.account);
    case "change":
      return changePassword(request.account, request.replaced_at, request);
    case "refill":
      return change("refill", request.account, request);
    case "rename":
      await rename(request.name);
      return status();
    default:
      return unavailable("the extension has no such operation");
  }
}

// What a request that failed unexpectedly is answered with.
function failed(request: Request): Replies[Request["op"]] {
  if (request?.op === "state" || request?.op === "rename") {
    return { name: "", connected: false, error: FAILED, missing: false };
  }
  return unavailable(FAILED);
}

chrome.runtime.onMessage.addListener((request: Request, sender, respond) => {
  if (!own(sender)) return;
  if ((request?.op === "import" || request?.op === "outcome") && !fromSettings(sender)) {
    respond(unavailable("only the settings page imports"));
    return;
  }
  answer(request)
    .catch(() => failed(request))
    .then(respond);
  return true;
});

chrome.runtime.onConnect.addListener((port) => {
  if (port.name !== PROGRESS && port.name !== REVEAL) bind(port);
  else if (!own(port.sender)) port.disconnect();
  else if (port.name === PROGRESS) watch(port);
  else reveal(port);
});

chrome.commands.onCommand.addListener((command) => {
  if (command === "fill") shortcut();
});

// The one item of the right-click menu does what the shortcut does, for a click
// in a frame too. The browser keeps the item while the worker is stopped, and may
// still have it when this runs again.
chrome.runtime.onInstalled.addListener(() => {
  chrome.contextMenus.removeAll(() => {
    chrome.contextMenus.create({
      id: "fill",
      title: "Sign in with acred",
      contexts: ["editable"],
      documentUrlPatterns: ["http://*/*", "https://*/*"],
    });
  });
});
chrome.contextMenus.onClicked.addListener(() => shortcut());

// Events that start the worker, or that find it without a host after one crashed.
chrome.runtime.onStartup.addListener(connect);
chrome.runtime.onInstalled.addListener(connect);
chrome.tabs.onActivated.addListener(wake);
chrome.tabs.onUpdated.addListener(wake);
serve(operations);
