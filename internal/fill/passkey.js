// The passkey script, which runs in the page's own world, since the page has to
// call what it puts in place of navigator.credentials.create() or get(), as
// arg.method says. Page scripts can
// read and change all of it, so acred trusts nothing it returns and sends it no
// secret.
function acredPasskey(op, arg) {
  "use strict";
  const { method } = arg;
  const key = Symbol.for(`acred.passkey.${method}`);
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

  // Puts acred's method in place for ttl milliseconds, or until the requests it
  // holds are over.
  const install = (ttl) => {
    const own = Object.getOwnPropertyDescriptor(credentials, method);
    const original = credentials[method];
    // Numbered from a random start, so that an answer for a request of an
    // earlier installation cannot go to one of this.
    const [first] = crypto.getRandomValues(new Uint32Array(1));
    const h = { waiting: new Map(), next: first, until: Date.now() + ttl };

    h.remove = () => {
      h.removed = true;
      clearTimeout(h.timer);
      if (credentials[method] === replacement) {
        if (own) Object.defineProperty(credentials, method, own);
        else delete credentials[method];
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

    // What the page asks for, as acred reads it.
    const asked = (publicKey) => {
      const challenge = encode(publicKey.challenge);
      // An entry of another type matches no passkey, and still limits the list.
      const ids = (list) =>
        Array.from(list ?? [], (c) => (c.type === "public-key" ? encode(c.id) : ""));
      if (method === "get") {
        return {
          challenge,
          rp: String(publicKey.rpId ?? ""),
          allowed: ids(publicKey.allowCredentials),
          verification: String(publicKey.userVerification ?? ""),
        };
      }
      return {
        challenge,
        rp: String(publicKey.rp?.id ?? ""),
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
    };

    const replacement = function (options) {
      // A conditional or silent request is made without the person asking to. A
      // page may also have kept this function after acred left.
      if (
        !options?.publicKey ||
        options.mediation === "conditional" ||
        options.mediation === "silent" ||
        h.removed
      ) {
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
        const request = { id, ...asked(publicKey) };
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
    Object.defineProperty(credentials, method, {
      configurable: true,
      writable: true,
      value: replacement,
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
    const authenticatorData = decode(answer.authenticatorData);
    const extensions = () => (request.credProps ? { credProps: { rk: true } } : {});
    let response;
    let json;
    if (method === "get") {
      response = own(AuthenticatorAssertionResponse.prototype, {
        clientDataJSON,
        authenticatorData,
        signature: decode(answer.signature),
        userHandle: decode(answer.userHandle),
      });
      json = {
        clientDataJSON: answer.clientDataJSON,
        authenticatorData: answer.authenticatorData,
        signature: answer.signature,
        userHandle: answer.userHandle,
      };
    } else {
      const attestationObject = decode(answer.attestationObject);
      const publicKey = decode(answer.publicKey);
      response = own(AuthenticatorAttestationResponse.prototype, {
        clientDataJSON,
        attestationObject,
        getAuthenticatorData: () => authenticatorData,
        getPublicKey: () => publicKey,
        getPublicKeyAlgorithm: () => answer.algorithm,
        getTransports: () => ["internal"],
      });
      json = {
        clientDataJSON: answer.clientDataJSON,
        attestationObject: answer.attestationObject,
        authenticatorData: answer.authenticatorData,
        publicKey: answer.publicKey,
        publicKeyAlgorithm: answer.algorithm,
        transports: ["internal"],
      };
    }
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
        response: json,
      }),
    });
  };

  if (hook && Date.now() >= hook.until) {
    hook.expire();
    hook = undefined;
  }
  switch (op) {
    case "wait":
      if (typeof credentials?.[method] !== "function") return { unsupported: true };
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
