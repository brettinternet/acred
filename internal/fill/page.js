// The page script. acred calls it in a private realm as function(op, arg), with
// `this` the realm's global object, where the chosen elements stay between calls.
// It must never throw or return a field's value.
function acred(op, arg) {
  const realm = this;
  const value = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value");

  // A field's name or id shadows the form property of the same name, so forms
  // are only read through the prototypes.
  const getter = (type, name) => Object.getOwnPropertyDescriptor(type.prototype, name).get;
  const listen = (target, type, listener, capture) =>
    EventTarget.prototype.addEventListener.call(target, type, listener, capture);
  const rootOf = (node) => Node.prototype.getRootNode.call(node);

  // Elements in tree order, descending into open shadow roots.
  function* walk(root) {
    for (const el of root.querySelectorAll("*")) {
      yield el;
      if (el.shadowRoot) yield* walk(el.shadowRoot);
    }
  }

  function usable(el) {
    if (el.type === "hidden" || el.hidden || el.readOnly || el.matches(":disabled")) return false;
    const box = el.getBoundingClientRect();
    return box.width > 0 && box.height > 0 && el.checkVisibility({ visibilityProperty: true });
  }

  const autocomplete = (el) => (el.getAttribute("autocomplete") || "").toLowerCase().split(/\s+/);

  function label(el) {
    const ids = (el.getAttribute("aria-labelledby") || "").split(/\s+/).filter(Boolean);
    return [
      ...[...(el.labels || [])].map((l) => l.textContent),
      ...ids.map((id) => el.getRootNode().getElementById(id)?.textContent),
      el.getAttribute("aria-label"),
    ]
      .filter(Boolean)
      .join(" ")
      .replace(/\s+/g, " ")
      .trim();
  }

  const describe = (el) => ({
    type: el.type,
    name: el.name,
    id: el.id,
    autocomplete: el.getAttribute("autocomplete") || "",
    label: label(el).slice(0, 80),
  });

  const refuse = (code, message, found = []) => ({ code, message, found: found.map(describe) });
  const none = (what) => refuse("no_field", `no ${what} field on the page`);
  const several = (what, found) =>
    refuse("ambiguous_field", `more than one ${what} field on the page`, found);

  function findLogin(inputs) {
    const passwords = inputs.filter(
      (el) => el.type === "password" && !autocomplete(el).includes("new-password"),
    );
    if (passwords.length > 1) return several("password", passwords);
    if (passwords.length === 1) {
      const password = passwords[0];
      const username = inputs
        .slice(0, inputs.indexOf(password))
        .findLast(
          (el) =>
            (el.type === "text" || el.type === "email") &&
            el.form === password.form &&
            !autocomplete(el).includes("one-time-code"),
        );
      return { username, secrets: [password] };
    }
    const users = inputs.filter((el) => {
      if (el.type !== "email" && el.type !== "text") return false;
      const text = `${el.name} ${el.id} ${label(el)}`;
      if (/search/i.test(text)) return false;
      return (
        el.type === "email" ||
        autocomplete(el).some((t) => t === "username" || t === "email") ||
        /user|e-?mail|log-?in|identifier/i.test(text)
      );
    });
    if (users.length === 0) return none("password or username");
    if (users.length > 1) return several("username", users);
    return { username: users[0], secrets: [] };
  }

  function findTOTP(inputs, digits) {
    // Single-character boxes are only ever filled as a whole row.
    const single = (el) => el.getAttribute("maxlength") === "1";
    const what = "verification code";

    let found = inputs.filter((el) => !single(el) && autocomplete(el).includes("one-time-code"));
    if (found.length === 0) {
      found = inputs.filter((el) => {
        if (!["text", "tel", "number"].includes(el.type) || single(el)) return false;
        const max = el.maxLength;
        if (max >= 0 && (max < digits || max > 10)) return false;
        const text = `${el.name} ${el.id} ${label(el)} ${el.placeholder}`;
        return (
          /otp|code|2fa|mfa|token/i.test(text) &&
          !/zip|postal|promo|coupon|discount|country|referr|gift/i.test(text)
        );
      });
    }
    if (found.length > 1) return several(what, found);
    if (found.length === 1) return { secrets: found };

    const rows = new Map();
    for (const el of inputs) {
      if (!single(el) || !["text", "tel", "number", "password"].includes(el.type)) continue;
      const owner = el.form || el.getRootNode();
      rows.set(owner, [...(rows.get(owner) || []), el]);
    }
    const fits = [...rows.values()].filter((row) => row.length === digits);
    if (fits.length === 0) return none(what);
    if (fits.length > 1) return several(what, fits.flat());
    return { secrets: fits[0] };
  }

  function detect() {
    const inputs = [...walk(document)].filter((el) => el instanceof HTMLInputElement && usable(el));
    const got = arg.kind === "totp" ? findTOTP(inputs, arg.digits) : findLogin(inputs);
    if (got.code) return got;
    const all = got.username ? [got.username, ...got.secrets] : got.secrets;
    got.form = all[0].form;
    if (arg.submit && (!got.form || all.some((el) => el.form !== got.form))) {
      return refuse(
        "no_submit_control",
        "the fields are not in one form, so there is no submit control; retry with submit off",
        all,
      );
    }
    if (arg.kind === "totp") got.filled = ["totp"];
    else {
      got.filled = got.username ? ["username"] : [];
      if (got.secrets.length) got.filled.push("password");
    }
    return got;
  }

  // Detects again and requires the elements chosen earlier.
  function recheck() {
    const got = detect();
    if (got.code) return got;
    const chosen = realm.chosen;
    const same =
      got.form === chosen.form &&
      got.username === chosen.username &&
      got.secrets.length === chosen.secrets.length &&
      got.secrets.every((el, i) => el === chosen.secrets[i]);
    return same ? {} : refuse("no_field", "the fields changed after they were detected; retry");
  }

  function set(el, v) {
    value.set.call(el, v);
    el.dispatchEvent(new Event("input", { bubbles: true, composed: true }));
    el.dispatchEvent(new Event("change", { bubbles: true }));
  }

  const left = (els) => els.every((el) => !el.isConnected || value.get.call(el) === "");

  // What shows that the page took the values: the secrets, else the username.
  const sent = () => (realm.chosen.secrets.length ? realm.chosen.secrets : [realm.chosen.username]);

  const selfSubmitted = () => realm.chosen.submitted || left(sent());

  function clear() {
    for (const el of realm.chosen.secrets) {
      if (el.isConnected && value.get.call(el) !== "") set(el, "");
    }
    return {};
  }

  function fill() {
    const changed = recheck();
    if (changed.code) return changed;
    const chosen = realm.chosen;
    if (chosen.form) listen(chosen.form, "submit", () => (chosen.submitted = true), true);
    if (chosen.username && arg.username !== undefined) set(chosen.username, arg.username);
    if (arg.password !== undefined) {
      // A handler for the username may have changed the field.
      const [password] = chosen.secrets;
      if (password.type !== "password") {
        return refuse("no_field", "the password field changed while filling; retry");
      }
      set(password, arg.password);
    }
    if (arg.code !== undefined) {
      const split = chosen.secrets.length > 1;
      chosen.secrets.forEach((el, i) => set(el, split ? arg.code[i] : arg.code));
    }
    return { submitted: selfSubmitted() };
  }

  // The form's default button, enabled or not, as pressing Enter would use.
  function defaultButton(form) {
    const controls = rootOf(form).querySelectorAll(
      "button, input[type=submit i], input[type=image i]",
    );
    return [...controls].find(
      (el) => el.form === form && (el.type === "submit" || el.type === "image"),
    );
  }

  // Reading state fires no events in the page, as checkValidity() would.
  const invalid = (form) => Element.prototype.matches.call(form, ":invalid");

  // Whether browser validation stands in the way of a submit: no submit event
  // was seen, validation applies, and the form is invalid both at the click and
  // now. A page that prevented the click handles it by script, which counts only
  // without a secret: with one, a script may still call requestSubmit().
  function blocked() {
    const { form, secrets, submitted, invalidAtClick, click } = realm.chosen;
    return (
      !submitted &&
      invalidAtClick &&
      !(secrets.length === 0 && click?.defaultPrevented) &&
      !getter(HTMLFormElement, "noValidate").call(form) &&
      !defaultButton(form)?.formNoValidate &&
      invalid(form)
    );
  }

  // Clears the secret fields, after the wait for a submit ran out or the fill
  // failed, and reports a submit that validation blocked.
  function giveUpWaiting() {
    let wasBlocked = false;
    try {
      wasBlocked = blocked();
    } finally {
      clear(); // even if reading the form throws
    }
    if (!wasBlocked) return {};
    return refuse(
      "submit_blocked",
      "the form does not pass browser validation and no submit was seen; " +
        "any secret fields were cleared",
    );
  }

  async function submit() {
    const { form } = realm.chosen;
    const giveUp = (message) => {
      clear();
      return refuse("no_submit_control", message);
    };
    const deadline = performance.now() + 1000;
    for (;;) {
      if (selfSubmitted()) return {};
      if (!getter(Node, "isConnected").call(form) || sent().some((el) => el.form !== form)) {
        return giveUp("the form changed while filling; the secret fields were cleared");
      }
      const button = defaultButton(form);
      if (!button?.matches(":disabled")) {
        realm.chosen.invalidAtClick = invalid(form);
        if (button) listen(button, "click", (e) => (realm.chosen.click = e), true);
        // From a timer, so that this call returns even if a handler opens a dialog.
        setTimeout(() => {
          if (button) HTMLElement.prototype.click.call(button);
          else HTMLFormElement.prototype.requestSubmit.call(form);
        }, 0);
        return {};
      }
      if (performance.now() > deadline) {
        return giveUp("the form's submit button stayed disabled; the secret fields were cleared");
      }
      await new Promise((resolve) => setTimeout(resolve, 50));
    }
  }

  switch (op) {
    case "origin":
      return { origin: self.origin };
    case "detect": {
      const got = detect();
      if (got.code) return got;
      realm.chosen = got;
      return { filled: got.filled };
    }
    case "check":
      return recheck();
    case "fill":
      return fill();
    case "submit":
      return submit();
    case "left":
      // Without a secret there is nothing to wait for unless the submit looks
      // blocked.
      return { left: left(sent()) || (!realm.chosen.secrets.length && !blocked()) };
    case "clear":
      return giveUpWaiting();
  }
}
