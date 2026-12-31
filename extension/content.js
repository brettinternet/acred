// Runs after page.js in the extension's isolated world of one document. It takes
// messages only over the ports it opens to the worker. Nothing here may log a
// message: a fill's arguments hold secrets.
globalThis.acredOpen ??= (name) => {
  const realm = {}; // page.js keeps the chosen elements on `this`
  const port = chrome.runtime.connect({ name });
  port.onMessage.addListener(async ({ id, op, arg }) => {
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
