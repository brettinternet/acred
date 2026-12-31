// The passkey script, which runs in the page's own world, since the page has to
// call what it puts in place of navigator.credentials.create(). Page scripts can
// read and change all of it, so acred trusts nothing it returns and sends it no
// secret.
function acredPasskey(op, arg) {
  "use strict";
  const key = Symbol.for("acred.passkey");
  const credentials = navigator.credentials;
  let hook = window[key];

  const bytes = (source) =>
    ArrayBuffer.isView(source)
      ? new Uint8Array(source.buffer, source.byteOffset, source.byteLength)
      : new Uint8Array(source);
  const encode = (source) =>
    btoa(Array.from(bytes(source), (b) => String.fromCharCode(b)).join(""))
      .replace(/\+/g, "-")
      .replace(/\//g, "_")
      .replace(/=+$/, "");
  const decode = (text) =>
    Uint8Array.from(atob(text.replace(/-/g, "+").replace(/_/g, "/")), (c) => c.charCodeAt(0))
      .buffer;
  const declined = () => new DOMException("The request timed out.", "NotAllowedError");

  // Puts acred's create() in place for ttl milliseconds, or until the requests
  // it holds are over.
  const install = (ttl) => {
    const own = Object.getOwnPropertyDescriptor(credentials, "create");
    const original = credentials.create;
    // Numbered from a random start, so that an answer for a request of an
    // earlier installation cannot go to one of this.
    const [first] = crypto.getRandomValues(new Uint32Array(1));
    const h = { waiting: new Map(), next: first, until: Date.now() + ttl };

    h.remove = () => {
      clearTimeout(h.timer);
      if (credentials.create === create) {
        if (own) Object.defineProperty(credentials, "create", own);
        else delete credentials.create;
      }
      if (window[key] === h) delete window[key];
    };
    // Ends one waiting call, with an error or a credential.
    h.settle = (id, error, credential) => {
      const entry = h.waiting.get(id);
      if (!entry) return;
      h.waiting.delete(id);
      entry.cleanup();
      // Resolved after this returns, so that a dialog the page then opens does
      // not keep acred from learning that the page has the credential.
      if (error) entry.reject(error);
      else setTimeout(() => entry.resolve(credential));
      if (!h.waiting.size) h.remove();
    };
    h.expire = () => {
      for (const id of [...h.waiting.keys()]) h.settle(id, declined());
      h.remove();
    };

    const create = function create(options) {
      // A conditional request registers without the person asking to.
      if (!options?.publicKey || options.mediation === "conditional") {
        return original.call(credentials, options);
      }
      if (Date.now() >= h.until) {
        h.expire();
        return original.call(credentials, options);
      }
      return new Promise((resolve, reject) => {
        const { signal, publicKey } = options;
        if (signal?.aborted) {
          reject(signal.reason);
          return;
        }
        const id = h.next++;
        const request = {
          id,
          rp: String(publicKey.rp?.id ?? ""),
          challenge: encode(publicKey.challenge),
          user: encode(publicKey.user.id),
          // 0 is no algorithm.
          algorithms: Array.from(publicKey.pubKeyCredParams ?? [], (p) =>
            p.type === "public-key" ? Number(p.alg) : 0,
          ),
          excluded: Array.from(publicKey.excludeCredentials ?? [], (c) => encode(c.id)),
          verification: String(publicKey.authenticatorSelection?.userVerification ?? ""),
          attachment: String(publicKey.authenticatorSelection?.authenticatorAttachment ?? ""),
          credProps: Boolean(publicKey.extensions?.credProps),
        };
        // A site aborts its earlier call just before it makes the next, which
        // acred is still there to take.
        const abort = () => {
          const entry = h.waiting.get(id);
          h.waiting.delete(id);
          entry.cleanup();
          entry.reject(signal.reason);
          setTimeout(() => {
            if (!h.waiting.size) h.remove();
          });
        };
        const timer = setTimeout(
          () => h.settle(id, declined()),
          Math.min(Number(publicKey.timeout) || ttl, h.until - Date.now()),
        );
        const cleanup = () => {
          clearTimeout(timer);
          signal?.removeEventListener("abort", abort);
        };
        signal?.addEventListener("abort", abort);
        h.waiting.set(id, { request, resolve, reject, cleanup });
      });
    };

    // A call that is waiting has its own timer, which ends no later.
    h.timer = setTimeout(() => {
      if (!h.waiting.size) h.remove();
    }, ttl);
    Object.defineProperty(credentials, "create", {
      configurable: true,
      writable: true,
      value: create,
    });
    window[key] = h;
    return h;
  };

  // The credential as the browser would give it. The inherited getters and
  // methods throw on an object the browser did not make, so each is defined.
  const credential = (answer, request) => {
    const own = (prototype, values) => {
      const properties = {};
      for (const [name, value] of Object.entries(values))
        properties[name] = { enumerable: true, value };
      return Object.create(prototype, properties);
    };
    const clientDataJSON = decode(answer.clientDataJSON);
    const attestationObject = decode(answer.attestationObject);
    const authenticatorData = decode(answer.authenticatorData);
    const publicKey = decode(answer.publicKey);
    const extensions = () => (request.credProps ? { credProps: { rk: true } } : {});
    const response = own(AuthenticatorAttestationResponse.prototype, {
      clientDataJSON,
      attestationObject,
      getAuthenticatorData: () => authenticatorData,
      getPublicKey: () => publicKey,
      getPublicKeyAlgorithm: () => answer.algorithm,
      getTransports: () => ["internal"],
    });
    return own(PublicKeyCredential.prototype, {
      id: answer.credentialId,
      rawId: decode(answer.credentialId),
      type: "public-key",
      authenticatorAttachment: "platform",
      response,
      getClientExtensionResults: extensions,
      toJSON: () => ({
        id: answer.credentialId,
        rawId: answer.credentialId,
        type: "public-key",
        authenticatorAttachment: "platform",
        clientExtensionResults: extensions(),
        response: {
          clientDataJSON: answer.clientDataJSON,
          attestationObject: answer.attestationObject,
          authenticatorData: answer.authenticatorData,
          publicKey: answer.publicKey,
          publicKeyAlgorithm: answer.algorithm,
          transports: ["internal"],
        },
      }),
    });
  };

  if (hook && Date.now() >= hook.until) {
    hook.expire();
    hook = undefined;
  }
  switch (op) {
    case "wait":
      if (typeof credentials?.create !== "function") return { unsupported: true };
      hook ??= install(arg.ttl);
      return { requests: Array.from(hook.waiting.values(), (entry) => entry.request) };
    case "pending":
      return { gone: !hook?.waiting.has(arg.id) };
    case "answer": {
      const entry = hook?.waiting.get(arg.id);
      if (!entry) return { gone: true };
      hook.settle(arg.id, null, credential(arg, entry.request));
      return { gone: false };
    }
    case "refuse":
      hook?.settle(arg.id, new DOMException("acred refused the request", arg.name));
      return {};
  }
  throw new Error("unknown operation");
}
