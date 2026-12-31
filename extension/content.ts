// Runs after page.js in the extension's isolated world of one document. It takes
// messages only over the ports it opens to the worker. Nothing here may log a
// message: a fill's arguments hold secrets.
globalThis.acredOpen ??= (name: string) => {
  const realm = {}; // page.js keeps the chosen elements on `this`
  const port = chrome.runtime.connect(undefined, { name });
  port.onMessage.addListener(async (message) => {
    const { id, op, arg } = message as { id: number; op: string; arg: unknown };
    let reply;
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
