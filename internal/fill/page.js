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

  function shown(el) {
    const box = el.getBoundingClientRect();
    return box.width > 0 && box.height > 0 && el.checkVisibility({ visibilityProperty: true });
  }

  const usable = (el) =>
    el.type !== "hidden" && !el.hidden && !el.readOnly && !el.matches(":disabled") && shown(el);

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

  // A field that takes one character of a code.
  const single = (el) => el.getAttribute("maxlength") === "1";

  // A masked code: a password input that says otp, 2fa, or mfa as a word of its
  // own, as "rootpassword" does not.
  function maskedCode(el) {
    if (el.type !== "password" || autocomplete(el).includes("current-password")) return false;
    const text = `${el.name} ${el.id} ${label(el)} ${el.placeholder}`
      .replace(/([a-z])([A-Z]|2fa)/g, "$1 $2")
      .replace(/([A-Z])([A-Z][a-z])/g, "$1 $2");
    return text.split(/[^a-z0-9]+/i).some((word) => /^(t?otp|2fa|mfa)$/i.test(word));
  }

  const ownText = (el) => `${el.name} ${el.id} ${label(el)} ${el.placeholder}`;

  function groupText(el) {
    const group = el.closest('fieldset, [role="group"]');
    if (!group) return "";
    return `${group.querySelector(":scope > legend")?.textContent ?? ""} ${label(group)}`;
  }

  const otherCodes = /zip|postal|promo|coupon|discount|country|referr|gift/i;

  // Whether, when signing in, el or its group says it takes some other code.
  function otherCode(el) {
    const text = `${ownText(el)} ${groupText(el)}`;
    const other = /invit|company/i.test(text) || otherCodes.test(text);
    return other && !/otp|2fa|mfa/i.test(text);
  }

  // The verification code inputs: `fields` is the one field or row to fill,
  // empty for none and null for more than one, and `all` is every match. Unless
  // broad, a field that only mentions a code or token does not count.
  function findCode(inputs, digits, broad) {
    let found = inputs.filter((el) => !single(el) && autocomplete(el).includes("one-time-code"));
    if (found.length === 0) {
      const names = broad ? /otp|code|2fa|mfa|token/i : /otp|2fa|mfa/i;
      found = inputs.filter((el) => {
        const typed = ["text", "tel", "number"].includes(el.type) || maskedCode(el);
        if (!typed || single(el) || markedUsername(el)) return false;
        const max = el.maxLength;
        if (max >= 0 && (max < digits || max > 10)) return false;
        const text = ownText(el);
        return names.test(text) && !(arg.only ? otherCodes.test(text) : otherCode(el));
      });
    }
    if (found.length > 0) return { all: found, fields: found.length === 1 ? found : null };

    // Single-character boxes are only ever filled as a whole row.
    const rows = new Map();
    for (const el of inputs) {
      if (!single(el) || !["text", "tel", "number", "password"].includes(el.type)) continue;
      const owner = el.form || el.getRootNode();
      rows.set(owner, [...(rows.get(owner) || []), el]);
    }
    const fits = [...rows.values()].filter(
      (row) =>
        row.length === digits &&
        (arg.only ||
          row.some((el) => autocomplete(el).includes("one-time-code")) ||
          !row.some(otherCode)),
    );
    return { all: fits.flat(), fields: fits.length > 1 ? null : (fits[0] ?? []) };
  }

  const markedUsername = (el) => autocomplete(el).some((t) => t === "username" || t === "email");

  function isUsername(el) {
    if (el.type !== "email" && el.type !== "text") return false;
    const text = `${el.name} ${el.id} ${label(el)}`;
    if (/search/i.test(text)) return false;
    return (
      el.type === "email" || markedUsername(el) || /user|e-?mail|log-?in|identifier/i.test(text)
    );
  }

  // A page that shows the password as typed has it in a text input.
  const asksForNew = (el) =>
    (el.type === "password" || el.type === "text") && autocomplete(el).includes("new-password");
  const newOnly = (found) => refuse("no_field", "the page asks for a new password", found);

  // Whether a name, ID, label, or placeholder of el says it repeats a password:
  // a word for repeating beside one for a password, or by itself.
  function repeatsPassword(el) {
    const again = /^(confirm(ation)?|repeat|retype|reenter|again|verify)$/i;
    const secret = /^(password|passwd|passphrase|passcode|pwd|pw|pass)$/i;
    // A name or ID may run them together, such as confirmNewPassword or re_password.
    const run =
      /(conf(irm)?|repeat|retype|reenter|verify)(new)?(pass|pwd|pw)|(pass(word|wd)?|pwd|pw)(conf|repeat|again)|^re(new)?(pass|pwd|pw)/;
    if ([el.name, el.id].some((text) => run.test(text.toLowerCase().replace(/[^a-z]/g, "")))) {
      return true;
    }
    return [el.name, el.id, label(el), el.placeholder].some((text) => {
      const words = text
        .replace(/([a-z])([A-Z])/g, "$1 $2")
        .split(/[^a-z0-9]+/i)
        .filter(Boolean)
        .join(" ")
        .replace(/\bre (type|enter)\b/gi, "re$1")
        .split(" ");
      return (
        words.some((word) => again.test(word)) &&
        (words.some((word) => secret.test(word)) || words.every((word) => again.test(word)))
      );
    });
  }

  // The inputs a new password goes into: the one or two marked for it, else the
  // one or two password inputs of a form that are not marked for the current
  // one, the second being the confirmation.
  function newInputs(inputs, every, isCode) {
    const open = inputs.filter(
      (el) =>
        el.type === "password" && !isCode(el) && !autocomplete(el).includes("current-password"),
    );
    const marked = inputs.filter((el) => asksForNew(el) && !isCode(el));
    const found = marked.length ? marked : open;
    const what = "new password";
    if (!found.length) return none(what);
    const form = found[0].form;
    if (found.length > 2 || found.some((el) => el.form !== form)) return several(what, found);
    // Beside one marked input, another may be its confirmation or the current
    // password: there is no telling which.
    const unmarked = open.filter((el) => el.form === form && !found.includes(el));
    if (marked.length === 1 && unmarked.length) return several(what, [...marked, ...unmarked]);
    // With an input of the form that cannot be filled yet, those that can may be
    // half a pair, or the current password alone.
    const held = every.filter(
      (el) =>
        !inputs.includes(el) &&
        el.form === form &&
        (form || shown(el)) &&
        !autocomplete(el).includes("current-password") &&
        (asksForNew(el) || (el.type === "password" && !isCode(el))),
    );
    if (held.length) {
      return refuse("no_field", "a password field of the form cannot be filled", held);
    }
    // Shown as typed, the password would be in every snapshot of the page.
    if (found.some((el) => el.type !== "password")) {
      return refuse("no_field", "the new password field shows what is typed", found);
    }
    // Beside one input, another that says it repeats a password is its
    // confirmation, wherever it is and however it shows.
    if (found.length === 1) {
      const repeats = inputs.filter(
        (el) =>
          el !== found[0] &&
          (el.type === "text" || el.type === "password") &&
          !isCode(el) &&
          !autocomplete(el).includes("current-password") &&
          repeatsPassword(el),
      );
      if (repeats.length) return several(what, [...found, ...repeats]);
    }
    // Unmarked inputs with a name or address between them belong to two forms in
    // all but markup.
    if (!marked.length && found.length === 2) {
      const between = inputs.slice(inputs.indexOf(found[0]) + 1, inputs.indexOf(found[1]));
      if (between.some((el) => el.type === "text" || el.type === "email")) {
        return several(what, found);
      }
    }
    return { fields: found };
  }

  // Chooses the elements to fill: those of the fields in arg.only, or, to sign
  // in, of whichever sign-in fields the page shows.
  function choose(inputs, every) {
    const unmistakable = findCode(inputs, arg.digits, false);
    const isCode = (el) =>
      unmistakable.all.includes(el) || autocomplete(el).includes("one-time-code") || maskedCode(el);
    const isNew = (el) => autocomplete(el).includes("new-password");
    const passwords = inputs.filter((el) => el.type === "password" && !isCode(el) && !isNew(el));
    const created = inputs.filter((el) => asksForNew(el) && !isCode(el));
    const asksNew = passwords.length === 0 && created.length > 0;
    const users = inputs.filter((el) => !isCode(el) && isUsername(el));
    const password = passwords.length === 1 ? passwords[0] : undefined;
    let fresh;
    if (arg.only?.includes("new-password")) {
      fresh = newInputs(inputs, every, isCode);
      if (fresh.code) return fresh;
    }
    // Beside a password the username is the field before it, marked or not.
    const anchor = fresh ? fresh.fields[0] : password;
    const before = anchor
      ? inputs
          .slice(0, inputs.indexOf(anchor))
          .filter(
            (el) =>
              (el.type === "text" || el.type === "email") && el.form === anchor.form && !isCode(el),
          )
      : [];
    // A registration may ask for a full name between the username and password.
    const username = anchor
      ? (fresh && before.findLast(isUsername)) || before.at(-1)
      : users.length === 1
        ? users[0]
        : undefined;
    const severalUsers = !anchor && users.length > 1;
    const what = "verification code";

    if (arg.only) {
      const wanted = (name) => arg.only.includes(name);
      if (wanted("password") && !password) {
        if (passwords.length > 1) return several("password", passwords);
        return asksNew ? newOnly(created) : none("password");
      }
      if (wanted("username") && !username) {
        return severalUsers ? several("username", users) : none("username");
      }
      const got = {
        username: wanted("username") ? username : undefined,
        passwords: fresh?.fields ?? (wanted("password") ? [password] : []),
        filled: arg.only,
      };
      if (wanted("totp")) {
        const rest = inputs.filter((el) => el !== got.username && !got.passwords.includes(el));
        const code = unmistakable.all.length ? unmistakable : findCode(rest, arg.digits, true);
        if (!code.fields) return several(what, code.all);
        if (code.fields.length === 0) return none(what);
        got.otp = code.fields;
      }
      return got;
    }

    // Signing in never fills a new password, nor submits a sign-up form.
    if (asksNew) return newOnly(created);
    if (passwords.length > 1) return several("password", passwords);
    // Beside a sign-in field, an invite or company code is not a verification code.
    const broad = !unmistakable.all.length && !passwords.length && !users.length;
    const code = broad ? findCode(inputs, arg.digits, true) : unmistakable;
    const have = (name) => arg.have.includes(name);
    if (severalUsers && (have("username") || !code.all.length)) return several("username", users);
    if (!code.fields && (have("totp") || (!password && !username))) return several(what, code.all);
    let otp = code.fields?.length ? code.fields : undefined;
    // A code asked for in another form is not part of this sign-in.
    if (password && otp && otp[0].form !== password.form) otp = undefined;
    // "Login code" reads as a username and as a code.
    if (
      !password &&
      username &&
      have("totp") &&
      !unmistakable.all.length &&
      findCode([username], arg.digits, true).fields?.length
    ) {
      return refuse(
        "ambiguous_field",
        "the field may take a username or a verification code; name the field to fill",
        [username],
      );
    }
    // In a form of its own, a field that only says code or token may be the one
    // the page is asking for.
    if (!password && username) {
      const apart = inputs.filter((el) => el.form !== username.form);
      const codes = unmistakable.all.length
        ? (otp ?? []).filter((el) => apart.includes(el))
        : findCode(apart, arg.digits, true).all;
      if (codes.length) {
        return refuse(
          "ambiguous_field",
          "the username and verification code fields are in different forms; name the field to fill",
          [username, ...codes],
        );
      }
    }
    const shown = [username && "username", password && "password", otp && "totp"].filter(Boolean);
    if (!shown.length) return none("password, username, or verification code");
    // A field without a value is left out if another can be filled. A password
    // never is: submitting without it would not sign in.
    const held = shown.filter((name) => name === "password" || have(name));
    const filled = held.length ? held : shown;
    return {
      username: filled.includes("username") ? username : undefined,
      passwords: password ? [password] : [],
      otp: filled.includes("totp") ? otp : undefined,
      filled,
    };
  }

  const allInputs = () => [...walk(document)].filter((el) => el instanceof HTMLInputElement);

  function detect() {
    const every = allInputs();
    const got = choose(every.filter(usable), every);
    if (got.code) return got;
    got.otp ??= [];
    got.secrets = [...got.passwords, ...got.otp];
    const all = got.username ? [got.username, ...got.secrets] : got.secrets;
    got.form = all[0].form;
    // Signing in never submits a form that asks for a new password, shown or
    // not. Outside forms only a shown one counts: a single-page app may keep a
    // hidden sign-up view around.
    const forms = new Set(all.map((el) => el.form));
    const created = every.filter(
      (el) => asksForNew(el) && forms.has(el.form) && (el.form || shown(el)),
    );
    if (!arg.only && created.length) return newOnly(created);
    if (arg.submit && (!got.form || all.some((el) => el.form !== got.form))) {
      return refuse(
        "no_submit_control",
        "the fields are not in one form, so there is no submit control; retry with submit off",
        all,
      );
    }
    return got;
  }

  // Detects again and requires the elements chosen earlier.
  function recheck() {
    const got = detect();
    if (got.code) return got;
    return same(got)
      ? {}
      : refuse("no_field", "the fields changed after they were detected; retry");
  }

  function same(got) {
    const chosen = realm.chosen;
    return (
      got.form === chosen.form &&
      got.username === chosen.username &&
      got.passwords.length === chosen.passwords.length &&
      got.secrets.length === chosen.secrets.length &&
      got.secrets.every((el, i) => el === chosen.secrets[i])
    );
  }

  // The page would register another password than the one stored.
  function tooShort() {
    if (!arg.only?.includes("new-password") || arg.password === undefined) return;
    const limits = realm.chosen.passwords.map((el) => el.maxLength);
    const short = limits.filter((max) => max >= 0 && max < arg.password.length);
    if (!short.length) return;
    return refuse(
      "no_field",
      `the site takes at most ${Math.min(...short)} characters in the new password field; ` +
        "save the account with a shorter password",
    );
  }

  // Long enough for a framework to render: two frames, or 50ms where none is drawn.
  const settle = () =>
    new Promise((resolve) => {
      requestAnimationFrame(() => requestAnimationFrame(resolve));
      setTimeout(resolve, 50);
    });

  // After a new password was written: refuses, having cleared it, unless the page
  // still has the same fields holding it.
  async function verify() {
    if (selfSubmitted()) return;
    const now = detect();
    const unchanged = !now.code && same(now);
    const kept = realm.chosen.passwords.every((el) => value.get.call(el) === arg.password);
    if (unchanged && kept) return;
    clear();
    await settle();
    if (now.code) {
      return {
        ...now,
        message: `${now.message}, after the new password was written; ${cleared()}`,
      };
    }
    if (unchanged) {
      return refuse("no_field", `the page changed the new password as it was filled; ${cleared()}`);
    }
    // A retry fills them all only if the page keeps them once emptied.
    const again = detect();
    const more =
      !again.code &&
      !same(again) &&
      realm.chosen.passwords.every((el) => again.passwords.includes(el));
    const retry = more ? "; retry to fill them all" : "";
    return refuse(
      "no_field",
      `the page changed the password fields as the new password was written; ${cleared()}${retry}`,
    );
  }

  function set(el, v) {
    value.set.call(el, v);
    el.dispatchEvent(new Event("input", { bubbles: true, composed: true }));
    el.dispatchEvent(new Event("change", { bubbles: true }));
  }

  const left = (els) => els.every((el) => !el.isConnected || value.get.call(el) === "");

  // What shows that the page took the values: the secrets, else the username.
  const sent = () => (realm.chosen.secrets.length ? realm.chosen.secrets : [realm.chosen.username]);

  // The inputs that hold a new password, whichever they are; none when the fill
  // writes no new password.
  const holding = () => allInputs().filter((el) => value.get.call(el) === realm.chosen.written);

  // An input a new password could go into, as a page replacing one would show.
  const takesNew = (el) =>
    el.type !== "hidden" &&
    shown(el) &&
    (asksForNew(el) ||
      (el.type === "password" &&
        !maskedCode(el) &&
        !autocomplete(el).some((t) => t === "current-password" || t === "one-time-code")));

  // Whether the page has submitted before acred did. Fields gone or empty show
  // it, but a new password may only have moved to another input.
  function selfSubmitted() {
    const { submitted, written } = realm.chosen;
    if (submitted) return true;
    if (!left(sent())) return false;
    return written === undefined || (!holding().length && !allInputs().some(takesNew));
  }

  // What to say after clear().
  const cleared = () =>
    holding().length
      ? "the page put the new password back, so it is still in the page"
      : "the secret fields were cleared";

  function clear() {
    for (const el of new Set([...realm.chosen.secrets, ...holding()])) {
      if (el.isConnected && value.get.call(el) !== "") set(el, "");
    }
    return {};
  }

  function fill() {
    const changed = recheck();
    if (changed.code) return changed;
    const chosen = realm.chosen;
    const created = arg.only?.includes("new-password");
    const long = tooShort();
    if (long) return long;
    if (created) chosen.written = arg.password;
    if (chosen.form) listen(chosen.form, "submit", () => (chosen.submitted = true), true);
    if (chosen.username && arg.username !== undefined) set(chosen.username, arg.username);
    for (const el of chosen.passwords) {
      // A handler for an earlier field may have changed this one.
      const current = created && autocomplete(el).includes("current-password");
      if (el.type !== "password" || current) {
        if (!created) return refuse("no_field", "the password field changed while filling; retry");
        clear();
        return settle().then(() =>
          refuse("no_field", `the new password field changed while filling; ${cleared()}`),
        );
      }
      set(el, arg.password);
    }
    if (arg.code !== undefined) {
      const split = chosen.otp.length > 1;
      chosen.otp.forEach((el, i) => set(el, split ? arg.code[i] : arg.code));
    }
    if (!created || selfSubmitted()) return { submitted: selfSubmitted() };
    // The submit checks again, after any wait for its button.
    chosen.verify = verify;
    return settle()
      .then(verify)
      .then((refusal) => refusal ?? { submitted: selfSubmitted() });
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
    const report = () => {
      const back = holding().length > 0;
      if (wasBlocked) {
        return refuse(
          "submit_blocked",
          "the form does not pass browser validation and no submit was seen; " +
            (back ? cleared() : "any secret fields were cleared"),
        );
      }
      return back ? refuse("no_field", `the form was submitted, but ${cleared()}`) : {};
    };
    return realm.chosen.written === undefined ? report() : settle().then(report);
  }

  async function submit() {
    const { form } = realm.chosen;
    const giveUp = async (why) => {
      clear();
      if (realm.chosen.written !== undefined) await settle();
      return refuse("no_submit_control", `${why}; ${cleared()}`);
    };
    const deadline = performance.now() + 1000;
    for (;;) {
      if (selfSubmitted()) return {};
      if (!getter(Node, "isConnected").call(form) || sent().some((el) => el.form !== form)) {
        return giveUp("the form changed while filling");
      }
      const button = defaultButton(form);
      if (!button?.matches(":disabled")) {
        const refusal = await realm.chosen.verify?.();
        if (refusal) return refusal;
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
        return giveUp("the form's submit button stayed disabled");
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
    case "check": {
      const got = recheck();
      return got.code ? got : (tooShort() ?? got);
    }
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
