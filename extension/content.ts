// Runs after page.js in the extension's isolated world of one document. It takes
// messages only over the ports it opens to the worker. Nothing here may log a
// message: a fill's arguments hold secrets.
globalThis.acredOpen ??= (name: string) => {
  const realm = {}; // page.js keeps the chosen elements on `this`
  const port = chrome.runtime.connect(undefined, { name });
  // The passkey script, which runs in the page's own world, asks for the word of
  // its call before it does anything. Only this document's content script has it.
  // The document's own page can ask too, and so could pass on only what is meant
  // for it anyway.
  let word: string | undefined;
  window.addEventListener("acred.ask", () => {
    if (word) window.dispatchEvent(new CustomEvent("acred.word", { detail: word }));
  });
  port.onMessage.addListener(async (message) => {
    const { id, op, arg } = message as { id: number; op: string; arg: unknown };
    let reply;
    if (op === "word") {
      word = arg as string;
      reply = { id };
      return port.postMessage(reply);
    }
    try {
      reply = { id, value: await acred.call(realm, op, arg) };
    } catch {
      reply = { id, failed: true }; // an exception can quote its arguments
    }
    try {
      port.postMessage(reply);
    } catch {
      // The realm was closed while the operation ran.
    }
  });
};
