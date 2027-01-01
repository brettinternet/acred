// The passkey script, which runs in the page's own world, since the page has to
// call what it puts in place of navigator.credentials.create() or get(), as
// arg.method says. Page scripts can
// read and change all of it, so acred trusts nothing it returns and sends it no
// secret.
function acredPasskey(op, arg) {
  "use strict";
  const { method } = arg;

  // Through the extension. The browser can run this in a document that has taken
  // the place of the one it was sent to, so nothing is done unless the extension's
  // script in that one, which alone was told arg.word, says it here and now.
  if (arg.word !== undefined) {
    // Each realm open on the document answers with its own, so any may be it.
    let heard = false;
    const hear = (event) => {
      if (event.detail === arg.word) heard = true;
    };
    window.addEventListener("acred.word", hear);
    window.dispatchEvent(new Event("acred.ask"));
    window.removeEventListener("acred.word", hear);
    if (!heard) return { moved: true };
  }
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
    const h = { waiting: new Map(), reading: 0, next: first, until: Date.now() + ttl };
    // Leaves once no call of the page waits, or is on the way to.
    const idle = () => {
      if (!h.waiting.size && !h.reading) h.remove();
    };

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
      idle();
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
        Array.from(list ?? [], (c) => (String(c.type) === "public-key" ? encode(c.id) : ""));
      // Absent is the page's host. Any other value is a name, "null" included.
      const name = (id) => (id === undefined ? null : String(id));
      if (method === "get") {
        return {
          challenge,
          rp: name(publicKey.rpId),
          allowed: ids(publicKey.allowCredentials),
          verification: String(publicKey.userVerification ?? ""),
        };
      }
      return {
        challenge,
        rp: name(publicKey.rp.id),
        user: encode(publicKey.user.id),
        // 0 is no algorithm.
        algorithms: Array.from(publicKey.pubKeyCredParams, (p) =>
          String(p.type) === "public-key" ? p.alg | 0 : 0,
        ),
        excluded: Array.from(publicKey.excludeCredentials ?? [], (c) => encode(c.id)),
        verification: String(publicKey.authenticatorSelection?.userVerification ?? ""),
        attachment: String(publicKey.authenticatorSelection?.authenticatorAttachment ?? ""),
        credProps: Boolean(publicKey.extensions?.credProps),
      };
    };

    // The getter throws for anything but a signal, whatever it looks like.
    const isSignal = (value) => {
      try {
        Object.getOwnPropertyDescriptor(AbortSignal.prototype, "aborted").get.call(value);
        return true;
      } catch {
        return false;
      }
    };

    // Fails as the browser's own method would for options it cannot read. With
    // an aborted signal it reads them and starts nothing. Its prototype's is
    // called, which nothing that wrapped the page's has replaced.
    const read = (options) => {
      const aborted = AbortSignal.abort();
      // The page's options, each member as the browser asks for it, with only
      // the signal replaced. What is no signal is left for it to refuse.
      const probe = new Proxy(
        {},
        {
          get: (_, name) => {
            const value = Reflect.get(options, name);
            return name === "signal" && (value === undefined || isSignal(value)) ? aborted : value;
          },
        },
      );
      return CredentialsContainer.prototype[method].call(credentials, probe).catch((error) => {
        if (error.name !== "AbortError") throw error;
      });
    };

    // The browser refuses these after the signal, so reading does not, and a
    // browser without the payment extension never refuses that. acred has to: one
    // asks for a failure, the other for another kind of signature. It ignores the
    // extensions it does not know.
    const unmet = ({ extensions }) => {
      const refusal = (name) => new DOMException("acred does not have the extension", name);
      if (method === "get") {
        if (extensions?.payment !== undefined) return refusal("NotAllowedError");
      } else if (extensions?.enforceCredentialProtectionPolicy || extensions?.payment?.isPayment) {
        return refusal("NotSupportedError");
      }
    };

    // Whether the call asks for something beside a passkey that acred cannot
    // answer: another kind of credential, or uiMode.
    const more = (options) =>
      method === "get"
        ? Boolean(options.password) ||
          ["federated", "identity", "otp", "digital", "uiMode"].some(
            (k) => options[k] !== undefined,
          )
        : ["password", "federated", "digital"].some((k) => options[k] !== undefined);

    // The page's call, which waits for acred.
    const hold = (options, aborted) => {
      if (h.removed || Date.now() >= h.until) {
        h.expire();
        return original.call(credentials, options);
      }
      return new Promise((resolve, reject) => {
        const { signal, publicKey } = options;
        if (signal?.aborted) {
          reject(signal.reason);
          // Aborted while it was read, acred goes as for a call that waited.
          if (!aborted) setTimeout(idle);
          return;
        }
        const refused = unmet(publicKey);
        if (refused) {
          reject(refused);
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
          setTimeout(idle);
        };
        const timer = setTimeout(
          () => h.settle(id, declined()),
          Math.min(publicKey.timeout >>> 0 || ttl, h.until - Date.now()),
        );
        const cleanup = () => {
          clearTimeout(timer);
          signal?.removeEventListener("abort", abort);
        };
        signal?.addEventListener("abort", abort);
        h.waiting.set(id, { request, resolve, reject, cleanup, claimedUntil: 0 });
      });
    };

    const replacement = function (options) {
      // A conditional or silent request is made without the person asking to. A
      // page may also have kept this function after acred left.
      if (
        !options?.publicKey ||
        options.mediation === "conditional" ||
        options.mediation === "silent" ||
        more(options) ||
        h.removed
      ) {
        return original.call(credentials, options);
      }
      const aborted = options.signal?.aborted;
      h.reading++;
      return read(options)
        .finally(() => h.reading--)
        .then(() => hold(options, aborted));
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
  // Whether another call of acred has the request to itself.
  const claimed = (entry) => entry.claim !== arg.claim && Date.now() < entry.claimedUntil;
  const entry = hook?.waiting.get(arg.id);
  // Fails one waiting call, unless another call of acred has it.
  const refuse = (id) => {
    const held = hook?.waiting.get(id);
    if (!held || claimed(held)) return;
    const message = "acred refused the request";
    hook.settle(
      id,
      arg.name === "TypeError" ? new TypeError(message) : new DOMException(message, arg.name),
    );
  };
  switch (op) {
    case "wait":
      if (typeof credentials?.[method] !== "function") return { unsupported: true };
      hook ??= install(arg.ttl);
      // No more than acred uses: the one request, or that there are several.
      if (hook.waiting.size > 1) return { several: true };
      return { request: hook.waiting.values().next().value?.request };
    case "pending":
      return { gone: !hook?.waiting.has(arg.id) };
    case "take":
      // Hands the request to one call, until it gives it back or, should it die,
      // the claim runs out.
      if (!hook?.waiting.has(arg.id)) return { gone: true };
      if (claimed(entry)) return { taken: true };
      entry.claim = arg.claim;
      entry.claimedUntil = Date.now() + arg.ttl;
      return { gone: false };
    case "release":
      if (entry?.claim === arg.claim) entry.claimedUntil = 0;
      return {};
    case "answer":
      if (!entry) return { gone: true };
      hook.settle(arg.id, null, credential(arg, entry.request));
      return { gone: false };
    case "refuse":
      refuse(arg.id);
      return {};
    case "refuseAll":
      for (const id of hook?.waiting.keys() ?? []) refuse(id);
      return {};
  }
  throw new Error("unknown operation");
}
