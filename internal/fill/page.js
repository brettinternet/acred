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

  // A node's text without what a text area or select inside it holds, for what
  // is matched to a name or shown to the caller. Detection reads all of it.
  function words(node) {
    if (node.nodeType === Node.TEXT_NODE) return node.data;
    if (node instanceof HTMLTextAreaElement || node instanceof HTMLSelectElement) return "";
    return node.nodeType === Node.ELEMENT_NODE ? [...node.childNodes].map(words).join("") : "";
  }

  const content = (node) => node.textContent;

  function label(el, textOf = content) {
    const ids = (el.getAttribute("aria-labelledby") || "").split(/\s+/).filter(Boolean);
    return [
      ...[...(el.labels || [])].map(textOf),
      ...ids.map((id) => el.getRootNode().getElementById(id)).map((l) => l && textOf(l)),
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
    label: label(el, words).slice(0, 80),
  });

  // A message is read by a person too, so what it would take to set the options
  // of a fill is in advice, for a caller that has them.
  const refuse = (code, message, found = [], advice = undefined) => ({
    code,
    message,
    found: found.map(describe),
    advice,
  });
  // The refusal of a document that has nothing to fill, which has acred look in
  // the frames of the page.
  const nothing = (message) => ({ ...refuse("no_field", message), empty: true });
  const none = (what) => nothing(`no ${what} field on the page`);
  const several = (what, found) =>
    refuse("ambiguous_field", `acred cannot tell which ${what} field to fill`, found);

  // A field that takes one character of a code.
  const single = (el) => el.getAttribute("maxlength") === "1";

  // An input that can be a box of a split code.
  const isBox = (el) => single(el) && ["text", "tel", "number", "password"].includes(el.type);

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

  const otherCodes =
    /zip|postal|promo|coupon|discount|country|referr|gift|card|cvv|cvc|csc|captcha|human/i;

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
      if (!isBox(el)) continue;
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

  // Words that ask for the code of a sign-in.
  function saysSignInCode(text) {
    const words = text
      .replace(/([a-z])([A-Z]|2fa)/g, "$1 $2")
      .replace(/([A-Z])([A-Z][a-z])/g, "$1 $2")
      .replace(/_/g, " ");
    return /verification|authenticat(or|ion)|one[- ]?time|(two|2)[- ]?(factor|step)|(?<![a-z])(t?otp|2fa|mfa)(?![a-z])/i.test(
      words,
    );
  }

  // Whether the input is called no more than a code, or a security code: by what
  // a person reads of it, or else by its name and ID.
  function calledCode(el) {
    const read = `${label(el)} ${el.placeholder}`.trim() || `${el.name} ${el.id}`;
    const words = read.toLowerCase().match(/[a-z]+/g) ?? [];
    const plain = /^(enter|your|the|a|security|code|passcode|token|digits?)$/;
    return words.length > 0 && words.every((word) => plain.test(word));
  }

  // The page's headings, as a person sees them.
  const headings = () =>
    [...walk(document)]
      .filter((h) => h.matches('h1, h2, h3, [role="heading"]'))
      .map((h) => h.innerText ?? "")
      .join(" ");

  // What of code a page after a secret was given asks for as the code of a
  // sign-in. filled are the other inputs that acred fills.
  function ofSignIn(code, filled) {
    const asks = (el) => {
      const named = autocomplete(el).filter((t) => !["", "on", "off"].includes(t));
      if (named.some((t) => t !== "one-time-code")) return false;
      // Such as a card's code or a captcha. A heading may say one of the words for
      // another reason, as a bank's may say card, which the site's own mark settles.
      if (otherCodes.test(named.length ? ownText(el) : `${ownText(el)} ${headings()}`))
        return false;
      // Such as a card number: the code is then of that form, not of a sign-in.
      const other = allInputs().some(
        (o) =>
          o.form === el.form &&
          !code.all.includes(o) &&
          !filled.includes(o) &&
          textTypes.includes(o.type) &&
          o.type !== "search" &&
          !markedSearch(o) &&
          usable(o),
      );
      if (other) return false;
      if (named.length || maskedCode(el) || saysSignInCode(ownText(el))) return true;
      return (
        (isBox(el) || calledCode(el)) && saysSignInCode(`${el.form?.innerText ?? ""} ${headings()}`)
      );
    };
    const all = code.all.filter(asks);
    if (all.length === code.all.length) return code;
    return { all, fields: all.length > 1 ? null : all };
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
  // The refusal of a new password, with the fields to fill instead, if any can
  // be told: acred does that for a person, and an agent reads it in retry.
  function newOnly(found, only) {
    const why = "the page asks for a new password";
    if (!only?.length) return { ...refuse("no_field", why, found), newPassword: true };
    const what = only.includes("new-password") ? "to register" : "to fill the rest";
    const advice = `${what}, fill only ${only.join(",")}, with submit off`;
    const refusal = refuse("no_field", why, found, advice);
    return { ...refusal, newPassword: true, retry: { only, submit: false } };
  }

  // Whether a name, ID, label, or placeholder of el says it repeats a password, in
  // English, German, French, or Spanish: a word for repeating beside one for a
  // password, or by itself.
  function repeatsPassword(el) {
    const english = /^(confirm(ation)?|repeat|retype|reenter|again|verify)$/;
    // "Password check" and "Password verification" may be of something else.
    const again = (word) =>
      wordKinds.confirm.test(word) ||
      (wordKinds.weak.test(word) && !/^(check|re|verification|verificacion)$/.test(word)) ||
      word === "repeti";
    // "Repetirclave" as two words. "Clave" is no part that splitWord knows.
    const unkeyed = (word) => {
      const parts = word.split(/^(clave)|(clave)$/).filter(Boolean);
      const split = parts.map((part) => (part === "clave" ? [part] : splitWord(part, 2)));
      return parts.length > 1 && split.every(Boolean) ? split.flat() : word;
    };
    // A name or ID may run them together, such as confirmNewPassword or re_password.
    const run =
      /(conf(irm)?|repeat|retype|reenter|verify)(new)?(pass|pwd|pw)|(pass(word|wd)?|pwd|pw)(conf|repeat|again)|^re(new)?(pass|pwd|pw)/;
    if ([el.name, el.id].some((text) => run.test(text.toLowerCase().replace(/[^a-z]/g, "")))) {
      return true;
    }
    return [el.name, el.id, label(el), el.placeholder].some((text) => {
      const words = apart(plain(text).match(/[a-z]+|\d+/g) ?? []).flatMap(unkeyed);
      // Whether every word is known, and they name a confirmation.
      const known = () => phrase(text, true) === "confirm";
      const repeating = words.filter(again);
      if (repeating.length && repeating.length === words.length) return true;
      // "Verificación de contraseña" repeats it, and a "código de verificación" does
      // not. Spelled as in English, such a word counts only beside one that is not.
      const foreign = words.some((word) => /^(motdepasse|mdp|contraseni?a|clave)$/.test(word));
      const noun = (word) =>
        /^(verificacion|repeticion|reingreso)$/.test(word) ||
        (foreign && /^(verification|repetition)$/.test(word));
      if (!repeating.length && !noun(words[0]) && !(words.some(noun) && known())) return false;
      // "Clave de confirmación" is a code, and "confirmación de clave" repeats one.
      const key = /\b(codigo|producto|licencia|clave (de )?(confirmacion|verifica[ct]ion))\b/.test(
        words.join(" "),
      );
      if (words.includes("clave") && !key) return true;
      // "Pass" may be a passport or a ticket where the words are not English, so it
      // counts only where the rest is known.
      const doubtful = (word) => word === "pass" && !repeating.some((other) => english.test(other));
      const named = (word) => isSecret(word) || /^(passphrase|passcode)$/.test(word);
      return (
        words.some((word) => named(word) && !doubtful(word)) || (words.some(doubtful) && known())
      );
    });
  }

  // Whether el says it repeats a password, in words or as password2 or
  // user[password2] does.
  const confirmation = (el) =>
    repeatsPassword(el) ||
    [el.name, el.id].some((text) => /(pass(word|wd)?|pwd|pw)[_-]?2\]?$/i.test(text));

  // The inputs a new password goes into: the one or two marked for it, else the
  // one or two password inputs of a form that are not marked for the current
  // one, the second being the confirmation.
  function newInputs(inputs, every, isCode, shownInputs) {
    const open = inputs.filter(
      (el) =>
        el.type === "password" && !isCode(el) && !autocomplete(el).includes("current-password"),
    );
    const marked = inputs.filter((el) => asksForNew(el) && !isCode(el));
    let found = marked.length ? marked : open;
    const what = "new password";
    if (!found.length) return none(what);
    const form = found[0].form;
    if (found.length > 2 || found.some((el) => el.form !== form)) return several(what, found);
    // Beside one marked input, another may be its confirmation or the current
    // password: there is no telling which.
    const unmarked = open.filter((el) => el.form === form && !found.includes(el));
    // For a person, the second of the two that says it repeats a password is
    // the confirmation of the first.
    if (marked.length === 1 && unmarked.length) {
      const pair = [...marked, ...unmarked].sort((a, b) => inputs.indexOf(a) - inputs.indexOf(b));
      if (!arg.person || pair.length !== 2 || !confirmation(pair[1])) {
        return several(what, [...marked, ...unmarked]);
      }
      found = pair;
    }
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
      const between = shownInputs.slice(
        shownInputs.indexOf(found[0]) + 1,
        shownInputs.indexOf(found[1]),
      );
      if (between.some((el) => el.type === "text" || el.type === "email")) {
        return several(what, found);
      }
    }
    return { fields: found };
  }

  // The one input that the site marks for the username of a form, or of the page,
  // and that a person can see.
  function ownUsername(inputs, form) {
    const marked = inputs.filter(
      (el) =>
        (form === undefined || el.form === form) &&
        autocomplete(el).includes("username") &&
        seen(el),
    );
    return marked.length === 1 ? marked[0] : undefined;
  }

  // Without accents or ß, and with the words of a camel-cased name apart.
  const plain = (text) =>
    text
      .normalize("NFD")
      .replace(/\p{M}/gu, "")
      .replace(/([a-z])([A-Z])/g, "$1 $2")
      .toLowerCase()
      .replace(/ß/g, "ss");

  // A node's text as a person reads it: not that of a button or an icon in it.
  const unread =
    'button, [role="button"], svg, mat-icon, .material-icons, [class*="material-icons-"], [class*="material-symbols-"], select, textarea';
  const reading = (node) => {
    if (node.nodeType === Node.TEXT_NODE) return node.data;
    if (node.nodeType !== Node.ELEMENT_NODE || node.matches(unread)) return "";
    return [...node.childNodes].map(reading).join("");
  };

  // The texts of el that a person reads or is told.
  function told(el) {
    const ids = (el.getAttribute("aria-labelledby") || "").split(/\s+/).filter(Boolean);
    const named = ids.map((id) => el.getRootNode().getElementById(id)).filter(Boolean);
    return [
      ...[...(el.labels || [])].map(reading),
      named.map(reading).join(" "),
      el.getAttribute("aria-label") ?? "",
      el.placeholder,
    ];
  }

  // The words for a password and about one, in English, German, French, and
  // Spanish, each to match a whole word.
  const word = (words) => new RegExp(`^(?:${words})$`);
  const wordKinds = {
    secret: word("password|passwd|passwort|pass|pwd|psw|pw|kennwort|motdepasse|mdp|contraseni?a"),
    filler: word(
      "your|the|a|an|enter|type|choose|create|account|user|login|ihr(?:es|en|e)?|dein(?:es|en|e)?|das" +
        "|eine?|votre|ton|le|une?|du|de|su|tu|el|la|una|del",
    ),
    current: word(
      "current|cur|old|existing|previous|(?:aktuell|bisherig|derzeitig|jetzig|vorherig)(?:es|er|en|em|e)?" +
        "|alt(?:es|er|en|em|e)?|actuelle|actuel|ancienne|ancien|existante|existant|courant|precedente" +
        "|precedent|anterieur|actual|anterior|antigu[oa]|viej[oa]|vigente|existente",
    ),
    new: word("new|neu(?:es|er|en|em|e)?|nouveau|nouvel|nuev[oa]"),
    confirm: word(
      "confirm(?:ation|acion|ez|ar|er|e|a)?|repeat|retype|reenter|best(?:a|ae)tig(?:en|ung|e)" +
        "|wiederhol(?:ung|en|t|e)|wdh|repeter|repetez|ressaisir|ressaisissez|retaper|retapez" +
        "|repetir|repetida|repite|repita|reingres(?:ar|e|a)|reescrib(?:ir|e|a)",
    ),
    // These repeat a password only where it is named: "Verification" may be of a code.
    weak: word(
      "verify|verification|verificacion|verific(?:ar|a|que)|verifi(?:er|ez)|check|again|re" +
        "|erneut|nochmals?|nuevamente",
    ),
  };
  const isSecret = (text) => wordKinds.secret.test(text);
  // A small word of German, French, or Spanish may say something in English, as
  // "su" and "del", and so may "alt" and "actual": each counts only beside that
  // language's word for a password.
  const onlyBeside = [
    [word("passwort|kennwort"), word("ihr(?:es|en|e)?|dein(?:es|en|e)?|das|eine?|alt")],
    [word("motdepasse|mdp"), word("votre|ton|le|une?|du|de")],
    [word("contraseni?a|clave"), word("su|tu|el|la|una|del|de|actual")],
  ];
  // What else a name or ID may hold, which says only how the form was built.
  const nameFiller = word("update|change|reset|signup|register|input|field|txt|ember|mat|mui|id");
  // The shapes of names that ASP.NET, Amazon, Microsoft, and shadcn build.
  const unbuilt = (name) =>
    name.replace(/^(ap_|i(?=[A-Z])|:r\w*:-form-item$|(ctl\d+[$_])?(MainContent[$_])?)/, "");

  // Whether a word may be part of one that is written together, as oldpassword.
  const isPart = (word) =>
    word === "user" ||
    Object.entries(wordKinds).some(([kind, re]) => kind !== "filler" && re.test(word));

  // word as at most so many words, or nothing.
  function splitWord(word, most) {
    if (isPart(word)) return [word];
    for (let i = 2; most > 1 && i < word.length - 1; i++) {
      const head = word.slice(0, i);
      const rest = isPart(head) && splitWord(word.slice(i), most - 1);
      if (rest) return [head, ...rest];
    }
  }

  // words with a phrase for one thing as one word, and those written together
  // apart.
  function apart(words) {
    const whole = words
      .join(" ")
      .replace(/\bmot de passe\b/g, "motdepasse")
      .replace(/\bre (type|enter)\b/g, "re$1")
      .replace(
        /\b(noch (ein)?mal|(de|a) nouveau|de nuevo|otra vez|(vuelv[ae]|volver) a)\b/g,
        "again",
      );
    return whole
      .split(" ")
      .filter(Boolean)
      .flatMap((word) => {
        const split = splitWord(word, 3);
        // Written together, the words have to name the password.
        return split?.some(isSecret) ? split : word;
      });
  }

  // The words of a text, those written together apart, marks of a required
  // field and of a least length aside.
  function wordsOf(text) {
    const aside =
      /\((required|erforderlich|obligatoire|obligatorio)\)|\b(at least|minimum|min\b\.?|mindestens|mind\.|au moins|al menos|minimo)( of)? ?\d{1,3}\+?( ?(characters?|chars|zeichen|caracteres))?( (minimum|min|minimo))?|\b\d{1,3}\+? ?(characters?|chars|zeichen|caracteres)( (minimum|min|minimo|or more))?/g;
    const said = plain(text.replace(/([A-Z])(?=[A-Z][a-z])/g, "$1 ")).replace(aside, " ");
    return apart(said.match(/\p{L}+/gu) ?? []);
  }

  // What the words of a text say: "current", "new", "confirm", or "password"
  // alone, "" for nothing, and undefined for anything else.
  function phrase(text, ofName) {
    // No phrase for a password is long.
    if (text.replace(/\s+/g, " ").trim().length > 200) return;
    const words = wordsOf(text);
    // A name of one or two letters says nothing.
    if (words.join("").length < (ofName ? 3 : 1)) return "";
    const found = new Set();
    for (const word of words) {
      // "Clave" in a name is a password, and in a label may be any key.
      let kind =
        ofName && word === "clave"
          ? "secret"
          : Object.entries(wordKinds).find(([, re]) => re.test(word))?.[0];
      kind ??= ofName && nameFiller.test(word) ? "filler" : undefined;
      if (!kind) return;
      found.add(kind);
    }
    const alone = (small) => {
      const of = onlyBeside.filter(([, re]) => re.test(small));
      return of.length > 0 && !of.some(([password]) => words.some((w) => password.test(w)));
    };
    if (words.some(alone)) return;
    const secret = found.has("secret");
    // A name such as mat-input-1 or user says nothing.
    if (ofName && found.size === 1 && found.has("filler")) return "";
    if (found.has("weak") && !secret) return;
    if (found.has("confirm") || found.has("weak")) {
      // A person reads "Confirm" or "Confirm new" alone, and not "Confirm your account".
      return !found.has("current") && (ofName || secret || !found.has("filler"))
        ? "confirm"
        : undefined;
    }
    if (!(ofName || secret) || (found.has("current") && found.has("new"))) return;
    return ["current", "new"].find((kind) => found.has(kind)) ?? (secret ? "password" : undefined);
  }

  // Which password el says it takes, by itself: "current", "new", "confirm", or
  // "password" for no more than that. Every text of it has to agree, so that one
  // unknown word refuses: it may be a PIN's or an answer's. A description, which
  // holds hints, is not read.
  function says(el) {
    const read = [...told(el), el.title];
    const named = [el.name, el.id].map(unbuilt);
    const kinds = new Set([
      ...read.map((text) => phrase(text, false)),
      ...named.map((text) => phrase(text, true)),
    ]);
    kinds.delete("");
    if (!kinds.size || kinds.has(undefined)) return;
    const password = kinds.delete("password");
    // A confirmation is of a new password.
    if (kinds.has("confirm")) kinds.delete("new");
    if (kinds.size > 1) return;
    // password2 says it repeats, where nothing says more.
    const second = named.some((text) => /(pass(word|wd)?|pwd|pw)[_-]?2\]?$/i.test(text));
    const [kind = second ? "confirm" : "password"] = kinds;
    // "Current" in a name and no word of a password anywhere may be of another
    // thing.
    const ofPassword = () => [...read, ...named].some((text) => wordsOf(text).some(isSecret));
    if (password || kind === "confirm" || ofPassword()) return kind;
  }

  // Whether el is the current one of a form whose new inputs are marked, by what
  // a person reads of it: each such text is a phrase for the current password or
  // says "password", and one of them, or its name or ID, is such a phrase. What
  // else its name, ID, or title holds does not matter.
  function namesCurrent(el) {
    // One that is to be created or chosen is new, whatever its name.
    if (told(el).some((text) => /\b(create|choose)\b/i.test(text))) return false;
    const read = told(el).map((text) => phrase(text, false));
    // A form's prefix says nothing of what the input takes.
    const named = [el.name, el.id].map((text) =>
      (text.match(/\[([^[\]]+)\]$/)?.[1] ?? text).replace(/^([a-z]+-\d+-|id_)/i, ""),
    );
    const isNamed = (text) => phrase(text, true) === "current" && wordsOf(text).some(isSecret);
    return (
      read.every((kind) => ["", "current", "password"].includes(kind)) &&
      (read.includes("current") || named.some(isNamed))
    );
  }

  // Whether el's title is, as a whole, a phrase of that kind. A word in it says
  // nothing, as in "Must differ from your current password".
  const titled = (el, kind) => phrase(el.title, false) === kind;

  // Whether a text of el has a word for the current password anywhere, "old" and
  // "alt" only alone or run together with a word for a password.
  function saysCurrent(el) {
    const sign =
      /current|existing|existent|previous|aktuell|bisherig|derzeitig|jetzig|vorherig|actuel|ancien|existant|courant|precedent|actual|anterior|antigu|vigente|(?<![a-z])(old|alt(es|e|en|er|em)?|viej[oa])(?![a-z])|(old|alt(es)?)(user)?(pass|pwd|pw|psw|kennwort)|(pass(word|wd|wort)?|pwd|psw|kennwort)(old|alt)(?![a-z])/;
    return (
      titled(el, "current") || [el.name, el.id, ...told(el)].some((text) => sign.test(plain(text)))
    );
  }

  // Whether el says, in a word that is known, that it takes a new password.
  const saysNew = (el) =>
    titled(el, "new") ||
    /(?<![a-z])(new(?![a-z])|new(?=pass|pwd|pw)|neu(es|er|en|em|e)?(?![a-z])|nouveau|nouvel|nuev[oa])/.test(
      plain(ownText(el)),
    );

  // Whether second is the confirmation of first, where both are marked as new and
  // either may be the current one, in words that are not all known: second has to
  // start by saying that it repeats, and first be new or differ in nothing else.
  // "Verify your identity" is no repeat of a new password.
  function surelyRepeats(first, second) {
    const repeats =
      /^(confirm(ation|ez|ar|e|er|acion)?|repeat|retype|reenter|verify|verification|bestatig(en|ung)|wiederhol(en|ung|e)|repeter|repetez|ressaisir|retapez|repetir|repite|repita)$/;
    const split = (text) =>
      plain(text)
        .split(/\P{L}+/u)
        .filter(Boolean)
        .join(" ")
        .replace(/\bre (type|enter)\b/g, "re$1")
        .split(" ");
    const begins =
      [label(second), second.placeholder].some((text) => repeats.test(split(text)[0])) ||
      [second.name, second.id].some((text) => split(text).some((word) => repeats.test(word)));
    const rest = (el) =>
      [label(el), el.placeholder, el.name, el.id]
        .map((text) =>
          split(text)
            .filter((word) => !repeats.test(word))
            .join(" "),
        )
        .join("\n");
    const doubtful = () => split(ownText(second)).some((word) => word.startsWith("verif"));
    return begins && (rest(first) === rest(second) || (saysNew(first) && !doubtful()));
  }

  // Chooses the inputs of a form that sets a password, as signing up, or with
  // arg.sets "change" changes one. Each is clearly the current or a new
  // password, or nothing is filled.
  function chooseSets(inputs, every) {
    const codes = findCode(inputs, arg.digits, false).all;
    const isCode = (el) =>
      codes.includes(el) || autocomplete(el).includes("one-time-code") || maskedCode(el);
    const isCurrent = (el) => autocomplete(el).includes("current-password");
    const typed = inputs.filter((el) => el.type === "password" && !isCode(el));
    // A form with one unmarked password input cannot be told from a sign-in.
    const beside = (el) => typed.filter((other) => other.form === el.form && !isCurrent(other));
    const sets =
      every.some((el) => asksForNew(el) && !isCode(el) && shown(el)) ||
      typed.some((el) => beside(el).length > (isCurrent(el) ? 0 : 1));
    if (!sets) {
      if (arg.sets === "create") return { absent: true };
      return refuse("no_field", "no form on this page changes a password", typed);
    }
    // Without a mark, an input that calls itself the current one is not one of
    // the new, wherever it is. It has more to say where no new one is marked.
    const marks = (form) => inputs.some((el) => el.form === form && asksForNew(el));
    const calledCurrent = (el) =>
      arg.sets === "change" &&
      el.type === "password" &&
      !asksForNew(el) &&
      (marks(el.form) ? namesCurrent(el) : says(el) === "current");
    const others = (list) => list.filter((el) => !calledCurrent(el) || isCode(el));
    const fresh = newInputs(others(inputs), others(every), isCode, others(inputs));
    if (fresh.code) return fresh;
    const passwords = fresh.fields;
    const [first] = passwords;
    const unclear = (found) =>
      refuse("ambiguous_field", "acred cannot tell which password is the new one", found);
    // An input that calls itself the current one is not a new one, however it is
    // marked, as one is to keep a browser from filling it.
    if (passwords.some(saysCurrent)) return unclear(passwords);
    // Without a mark, each says which it is: one the new password, which a
    // sign-up may call no more than a password, and any other its confirmation.
    const kinds = passwords.map(says);
    const isNew = (kind) => kind === "new" || (arg.sets === "create" && kind === "password");
    const marked = passwords.some(asksForNew);
    const one = kinds.filter(isNew).length;
    const unsaid = passwords.some(
      (el, i) => !asksForNew(el) && kinds[i] !== "confirm" && !isNew(kinds[i]),
    );
    if (unsaid || (!marked && one !== 1)) return unclear(passwords);
    let current;
    if (arg.sets === "change") {
      const rest = typed.filter((el) => el.form === first.form && !passwords.includes(el));
      const [other] = rest;
      // Unmarked, it is the current one only if it says so: it may as well take
      // a PIN or an answer.
      const told = !other || (rest.length === 1 && (isCurrent(other) || calledCurrent(other)));
      if (!told) return unclear([...rest, ...passwords]);
      current = other;
      // Nor is one that calls itself new the current one, however it is marked.
      // "Confirm your password" may be of the current one, so its mark decides.
      if (current && isCurrent(current) && saysNew(current)) {
        return unclear([current, ...passwords]);
      }
      // With no current one, the first of two may be it, whatever it says of
      // confirming and however it is marked.
      const pair = () =>
        (["new", "password"].includes(kinds[0]) && kinds[1] === "confirm") ||
        (passwords.every(asksForNew) && surelyRepeats(...passwords));
      if (!current && passwords.length === 2 && !pair()) return unclear(passwords);
      // One that cannot be filled must not be left to pass for filled.
      const held = every.filter(
        (el) =>
          el !== current &&
          !passwords.includes(el) &&
          el.form === first.form &&
          (isCurrent(el) || calledCurrent(el)) &&
          shown(el),
      );
      if (held.length) {
        return refuse("no_field", "the current password field cannot be filled", held);
      }
    }
    const marksUser =
      arg.sets === "create" && arg.have.includes("username")
        ? ownUsername(inputs, first.form)
        : undefined;
    const secrets = current ? [current, ...passwords] : passwords;
    const limits = passwords.map((el) => el.maxLength).filter((max) => max >= 0);
    const least = passwords.map((el) => el.minLength).filter((min) => min > 0);
    return {
      username: marksUser,
      current,
      passwords,
      named: [],
      otp: [],
      secrets,
      all: marksUser ? [marksUser, ...secrets] : secrets,
      form: first.form,
      filled: [
        ...(marksUser ? ["username"] : []),
        ...(current ? ["password"] : []),
        "new-password",
      ],
      limit: limits.length ? Math.min(...limits) : 0,
      least: least.length ? Math.max(...least) : 0,
    };
  }

  // The inputs that set a new password without saying so: the one or two
  // password inputs without a mark that follow, in its form, the one marked for
  // the current password. Where the next one repeats it, as a confirmation, the
  // marked one may be a new password, and none is told apart.
  function unmarkedNew(passwords) {
    const [current, ...rest] = passwords;
    const marked = (el) => autocomplete(el).includes("current-password");
    const told =
      rest.length > 0 &&
      rest.length < 3 &&
      marked(current) &&
      rest.every((el) => !marked(el) && el.form === current.form) &&
      !confirmation(rest[0]);
    return told ? rest : [];
  }

  const norm = (text) => (text || "").replace(/\s+/g, " ").trim().toLowerCase();

  // The texts a named field's name may equal.
  function names(el) {
    const ids = (el.getAttribute("aria-labelledby") || "").split(/\s+/).filter(Boolean);
    return [
      el.name,
      el.id,
      el.getAttribute("aria-label"),
      el.placeholder,
      ...[...(el.labels || [])].map(words),
      ids
        .map((id) => el.getRootNode().getElementById(id))
        .map((l) => (l ? words(l) : ""))
        .join(" "),
    ].map(norm);
  }

  // Marked as a search, and worded as one, which "Elasticsearch URL" also is.
  const markedSearch = (el) =>
    el.type === "search" ||
    el.getAttribute("role") === "searchbox" ||
    Element.prototype.closest.call(el, 'search, [role="search"]') !== null;
  const searches = (el) => markedSearch(el) || /search/i.test(ownText(el));

  const textTypes = ["text", "email", "tel", "number", "url", "search", "password"];

  // Whether a named field may take el, which is not a one-time code. An input
  // marked for a password acred knows is never taken, and a value that is not
  // secret never goes where typing is hidden. Signing in also leaves searches.
  const takes = (field, el) =>
    textTypes.includes(el.type) &&
    !autocomplete(el).some((t) => t === "current-password" || t === "new-password") &&
    (field.secret || el.type !== "password") &&
    (arg.only || !searches(el)) &&
    names(el).includes(norm(field.name));

  // Gives each named field its one input among those that count.
  function assign(matched, counts) {
    const named = [];
    for (const { field, found } of matched) {
      const here = found.filter(counts);
      if (here.length > 1) return several(field.name, here);
      if (!here.length) continue;
      if (named.some((n) => n.el === here[0])) {
        return refuse("ambiguous_field", "an input matches more than one further field", here);
      }
      named.push({ field, el: here[0], type: here[0].type });
    }
    return { named };
  }

  // Chooses the elements to fill: those of the fields in arg.only, or, to sign
  // in, of whichever sign-in fields the page shows. `boxes` are the page's
  // other controls that take text or a choice.
  function choose(inputs, every, boxes) {
    const unmistakable = findCode(inputs, arg.digits, false);
    const isCode = (el) =>
      unmistakable.all.includes(el) || autocomplete(el).includes("one-time-code") || maskedCode(el);
    const isNew = (el) => autocomplete(el).includes("new-password");
    const have = (name) => arg.have.includes(name);
    const isPassword = (el) => el.type === "password" && !isCode(el) && !isNew(el);
    const isUser = (el) => !isCode(el) && isUsername(el);
    // Whether the page is one where a field that only says code or token is it.
    const wordedCode =
      !unmistakable.all.length && !inputs.some((el) => isPassword(el) || isUser(el));
    // What would be taken as the code on its wording alone stays the code's,
    // whatever a named field is called, unless --only lists that field.
    const codes = (arg.only ? arg.only.includes("totp") : have("totp") && wordedCode)
      ? findCode(inputs, arg.digits, true).all
      : [];
    // Named matches are claimed first, listed or not, and the rest is detected
    // among the inputs they leave.
    const listed = (field) => !arg.only || arg.only.includes(field.name);
    const matched = (arg.named ?? []).map((field) => ({
      field,
      found: inputs.filter(
        (el) =>
          !isCode(el) && !(codes.includes(el) && !(arg.only && listed(field))) && takes(field, el),
      ),
    }));
    const claimed = new Set(matched.flatMap((m) => m.found));
    const free = inputs.filter((el) => !claimed.has(el));
    // A person's fill takes the current password alone from a form that changes
    // it, whether or not its new inputs are marked. A list without the password
    // has no use for telling them apart.
    const typed = free.filter(isPassword);
    const wantsPassword = !arg.only || arg.only.includes("password");
    const unmarked = arg.person && wantsPassword ? unmarkedNew(typed) : [];
    const passwords = typed.filter((el) => !unmarked.includes(el));
    const created = free.filter((el) => asksForNew(el) && !isCode(el));
    const asksNew = passwords.length === 0 && created.length > 0;
    const users = free.filter(isUser);
    // When a form, or the page, sets or changes a password, a person's fill
    // takes the username only as ownUsername finds it.
    // In a form element, the one mark a person can see, on an input of any type,
    // says where the username goes, if it can take one and no password stands
    // between it and the anchor. Elsewhere it may belong to another sign-in or
    // sign-up part.
    const siteUsername = (anchor) => {
      if (!anchor.form) return;
      const marked = every.filter(
        (el) => el.form === anchor.form && autocomplete(el).includes("username") && seen(el),
      );
      const [el] = marked;
      if (marked.length !== 1 || !free.includes(el) || isCode(el)) return;
      if (!["text", "email", "tel"].includes(el.type)) return;
      const from = every.indexOf(el);
      const to = every.indexOf(anchor);
      if (from > to || every.slice(from + 1, to).some((other) => other.type === "password")) return;
      return el;
    };
    // The username input that goes with anchor, a password, or a new one if
    // fresh.
    const usernameFor = (anchor, fresh) => {
      const marked = siteUsername(anchor);
      if (marked) return marked;
      // Else it is the field before the password, marked or not.
      const before = free
        .slice(0, free.indexOf(anchor))
        .filter(
          (el) =>
            (el.type === "text" || el.type === "email") && el.form === anchor.form && !isCode(el),
        );
      // A registration may ask for a full name between the username and password.
      return (fresh && before.findLast(isUsername)) || before.at(-1);
    };
    const newPasswords = () =>
      newInputs(
        free,
        every.filter((el) => !claimed.has(el)),
        isCode,
        inputs,
      );
    const marks = (el) => Boolean(el) && autocomplete(el).includes("username");
    // username is listed beside new-password for a person's fill, which needs a
    // marked input to take it, and for an agent only if its call also puts it
    // into one.
    const registers = () => {
      let takes = have("username") && Boolean(ownUsername(free, created[0].form));
      if (takes && !arg.person) {
        const [first] = newPasswords().fields ?? [];
        takes = Boolean(first) && marks(usernameFor(first, true));
      }
      return takes ? ["username", "new-password"] : ["new-password"];
    };
    const password = passwords.length === 1 ? passwords[0] : undefined;
    let fresh;
    if (arg.only?.includes("new-password")) {
      fresh = newPasswords();
      if (fresh.code) return fresh;
    }
    const anchor = fresh ? fresh.fields[0] : password;
    let username = anchor
      ? usernameFor(anchor, Boolean(fresh))
      : users.length === 1
        ? users[0]
        : undefined;
    // Where a person's fill lists fields for a form that sets or changes a
    // password, the username goes only where ownUsername finds it.
    if (arg.person && arg.only) {
      const form = (anchor ?? username)?.form;
      const sets =
        arg.only.includes("new-password") ||
        unmarked.length > 0 ||
        every.some((el) => asksForNew(el) && el.form === form && (el.form || shown(el)));
      if (sets) username = ownUsername(free, form);
    }
    const severalUsers = !anchor && users.length > 1;
    const what = "TOTP code";

    if (arg.only) {
      const wanted = (name) => arg.only.includes(name);
      if (wanted("password") && !password) {
        if (passwords.length > 1) return several("password", passwords);
        return asksNew ? newOnly(created, registers()) : none("password");
      }
      if (wanted("username") && !username) {
        return severalUsers ? several("username", users) : none("username");
      }
      const asked = matched.filter((m) => listed(m.field));
      for (const { field, found } of asked) {
        if (!found.length) return none(field.name);
      }
      const assigned = assign(asked, () => true);
      if (assigned.code) return assigned;
      const got = {
        named: assigned.named,
        username: wanted("username") ? username : undefined,
        passwords: fresh?.fields ?? (wanted("password") ? [password] : []),
        filled: arg.only,
      };
      if (wanted("totp")) {
        const rest = free.filter((el) => el !== got.username && !got.passwords.includes(el));
        const code = unmistakable.all.length ? unmistakable : findCode(rest, arg.digits, true);
        if (!code.fields) return several(what, code.all);
        if (code.fields.length === 0) return none(what);
        got.otp = code.fields;
      }
      return got;
    }

    // Signing in never fills a new password, nor submits a sign-up form.
    if (asksNew) return newOnly(created, registers());
    if (passwords.length > 1) return several("password", passwords);
    // Beside a sign-in field, an invite or company code is not a verification code.
    let code = wordedCode ? findCode(free, arg.digits, true) : unmistakable;
    // Once a secret was given, only a page that asks for one goes on with the
    // sign-in, and not one with a newsletter form. Its code is held to more than
    // that of a first page.
    if (arg.after) code = ofSignIn(code, [username, ...claimed]);
    if (
      arg.after &&
      !passwords.length &&
      !code.all.length &&
      !matched.some(({ field, found }) => field.secret && found.length)
    ) {
      return nothing("no sign-in form on this page");
    }
    if (severalUsers && (have("username") || !code.all.length)) return several("username", users);
    if (!code.fields && (have("totp") || (!password && !username))) return several(what, code.all);
    let otp = code.fields?.length ? code.fields : undefined;
    // On a page that the person neither saw nor gave, an email address alone may
    // be for a newsletter.
    if (
      arg.unseen &&
      !password &&
      !otp &&
      username &&
      !autocomplete(username).includes("username") &&
      !matched.some(({ field, found }) => field.secret && found.length)
    ) {
      return refuse("no_field", "no sign-in form on this page");
    }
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
        "acred cannot tell whether the field takes a username or a TOTP code",
        [username],
        "name the field to fill",
      );
    }
    // In a form of its own, a field that only says code or token may be the one
    // the page is asking for.
    if (!password && username) {
      const apart = free.filter((el) => el.form !== username.form);
      const codes = unmistakable.all.length
        ? (otp ?? []).filter((el) => apart.includes(el))
        : findCode(apart, arg.digits, true).all;
      if (codes.length) {
        return refuse(
          "ambiguous_field",
          "the username and TOTP code fields are in different forms",
          [username, ...codes],
          "name the field to fill",
        );
      }
    }
    // A named field is part of this sign-in only in its form.
    const anchored = password ?? otp?.[0] ?? username;
    const assigned = assign(matched, (el) => !anchored || el.form === anchored.form);
    if (assigned.code) return assigned;
    const { named } = assigned;
    if (!password && !otp && username && !named.length && claimed.size) {
      return refuse(
        "ambiguous_field",
        "the username and further fields are in different forms",
        [username, ...claimed],
        "name the field to fill",
      );
    }
    if (!anchored && new Set(named.map((n) => n.el.form)).size > 1) {
      return refuse(
        "ambiguous_field",
        "the further fields are in different forms",
        named.map((n) => n.el),
        "name the fields to fill",
      );
    }
    const present = [username && "username", password && "password", otp && "totp"].filter(Boolean);
    if (!present.length && !named.length) {
      return nothing("no sign-in form on this page");
    }
    // A field without a value is left out if another can be filled. A password
    // never is: submitting without it would not sign in.
    const held = present.filter((name) => name === "password" || have(name));
    const filled = held.length || named.length ? held : present;
    // With named fields alone, their form must show nothing else: a settings
    // page has inputs that happen to match, and submitting it would save it.
    if (!filled.length) {
      const chosen = named.map((n) => n.el);
      const others = [...every, ...boxes].filter(
        (el) =>
          el.form === chosen[0].form &&
          !chosen.includes(el) &&
          !["hidden", "checkbox", "radio", "button", "submit", "reset", "image"].includes(
            el.type,
          ) &&
          shown(el) &&
          !markedSearch(el),
      );
      if (others.length) {
        return refuse(
          "no_field",
          "the form asks for more than further fields, so nothing was filled",
          others,
          "name the fields to fill",
        );
      }
    }
    return {
      username: filled.includes("username") ? username : undefined,
      passwords: password ? [password] : [],
      unmarked,
      otp: filled.includes("totp") ? otp : undefined,
      named,
      filled: [...filled, ...named.map((n) => n.field.name)],
      // What to say if the form turns out to ask for a new password.
      marked: Boolean(ownUsername(free, password?.form)) && (arg.person || marks(username)),
      register: created.length ? registers() : undefined,
    };
  }

  const allInputs = () => [...walk(document)].filter((el) => el instanceof HTMLInputElement);

  function detect() {
    const controls = [...walk(document)];
    const every = controls.filter((el) => el instanceof HTMLInputElement);
    const boxes = controls.filter(
      (el) => el instanceof HTMLTextAreaElement || el instanceof HTMLSelectElement,
    );
    if (arg.sets) return chooseSets(every.filter(usable), every);
    const got = choose(every.filter(usable), every, boxes);
    if (got.code) return got;
    got.otp ??= [];
    // A secret value comes only with the calls made once the secret is read.
    const unfit = got.named.filter((n) => n.field.value && !holds(n, n.field.value));
    if (unfit.length) {
      return refuse(
        "no_field",
        "an input cannot hold its further field's value",
        unfit.map((n) => n.el),
      );
    }
    const secret = got.named.filter((n) => n.field.secret);
    got.secrets = [...got.passwords, ...secret.map((n) => n.el), ...got.otp];
    const plain = got.named.filter((n) => !n.field.secret).map((n) => n.el);
    const all = [got.username, ...plain, ...got.secrets].filter(Boolean);
    got.all = all;
    got.form = all[0].form;
    // Signing in never submits a form that asks for a new password, shown or
    // not. Outside forms only a shown one counts: a single-page app may keep a
    // hidden sign-up view around.
    const forms = new Set(all.map((el) => el.form));
    const created = every.filter(
      (el) =>
        (asksForNew(el) || got.unmarked?.includes(el)) &&
        forms.has(el.form) &&
        (el.form || shown(el)),
    );
    if (!arg.only && created.length) return newOnly(created, instead(got, created));
    // A person finishes a form that asks for more than is filled, and sends it.
    got.more =
      arg.person &&
      arg.submit &&
      every.some((el) => forms.has(el.form) && !all.includes(el) && blank(el));
    const submit = arg.submit && !got.more;
    // A secret shown as typed would be in every snapshot of the page, so it
    // goes into such an input only for a submit to take it away.
    const exposed = secret.map((n) => n.el).filter((el) => el.type !== "password");
    if (!submit && exposed.length) {
      return refuse(
        "no_field",
        "a secret field's input shows what is typed, so it was not filled",
        exposed,
        "fill it with submit on",
      );
    }
    if (submit && (!got.form || all.some((el) => el.form !== got.form))) {
      return refuse(
        "no_submit_control",
        "the fields are not in one form, so acred cannot submit",
        all,
        "retry with submit off",
      );
    }
    return got;
  }

  // What to fill instead of signing in to a form that asks for a new password,
  // or nothing if that cannot be told.
  function instead(got, created) {
    const [password] = got.passwords;
    if (password && !autocomplete(password).includes("current-password")) {
      // Beside a single new password input, an unmarked one may be its pair and
      // not the current password.
      const [first] = created;
      const after = first.compareDocumentPosition(password) & Node.DOCUMENT_POSITION_FOLLOWING;
      if (created.length === 1 && confirmation(after ? password : first)) {
        // Only a person's fill takes the two as a new password and its
        // confirmation.
        return arg.person ? got.register : undefined;
      }
      if (repeatsPassword(password) || (created.length === 1 && after)) return;
    }
    return got.filled.filter((name) => name !== "username" || got.marked);
  }

  // Whether a person can see el and reach it, as they cannot an input that a
  // site hides to catch robots.
  function seen(el) {
    if (!usable(el) || el.tabIndex < 0) return false;
    if (!el.checkVisibility({ visibilityProperty: true, opacityProperty: true })) return false;
    const boxOf = (node) => Element.prototype.getBoundingClientRect.call(node);
    const box = boxOf(el);
    // Padding and borders give an input of no size a box, so its content counts.
    const { paddingLeft, paddingRight, paddingTop, paddingBottom } = getComputedStyle(el);
    if (el.clientWidth - parseFloat(paddingLeft) - parseFloat(paddingRight) <= 1) return false;
    if (el.clientHeight - parseFloat(paddingTop) - parseFloat(paddingBottom) <= 1) return false;
    if (box.right + scrollX <= 0 || box.bottom + scrollY <= 0) return false;
    const parentOf = getter(Node, "parentElement");
    // Where a person can bring el: its box, or that of a scroller around it.
    const reach = { left: box.left, right: box.right, top: box.top, bottom: box.bottom };
    // Absolute and fixed boxes are not clipped by all that is around them.
    let position = "static";
    for (let node = el; node; node = parentOf.call(node) ?? rootOf(node).host) {
      if (Element.prototype.getAttribute.call(node, "aria-hidden") === "true") return false;
      if (node === document.body || node === document.documentElement) continue;
      const style = getComputedStyle(node);
      const clippedAway =
        /^(inset\((50|100)%|circle\(0(px|%)?[ )]|polygon\((0(px|%)? 0(px|%)?(, |\)))+)/;
      if (clippedAway.test(style.clipPath)) return false;
      const taken = style.position === "absolute" || style.position === "fixed";
      const moved = taken || (style.position === "relative" && parseFloat(style.left) > 0);
      if (moved && box.left >= document.documentElement.clientWidth) return false;
      if (taken) {
        const sides = style.clip.match(/-?[\d.]+|auto/g) ?? [];
        const [top, right, bottom, left] = sides.map(Number.parseFloat);
        if (right - left <= 1 || bottom - top <= 1) return false;
      }
      const holds =
        position === "static" || (position === "absolute" && style.position !== "static");
      if (node !== el && holds) {
        const outer = boxOf(node);
        for (const [overflow, start, end] of [
          [style.overflowX, "left", "right"],
          [style.overflowY, "top", "bottom"],
        ]) {
          if (overflow === "visible") continue;
          // What a person can scroll to is not clipped away.
          if (/^(auto|scroll)$/.test(overflow) && outer[end] - outer[start] > 1) {
            reach[start] = outer[start];
            reach[end] = outer[end];
          } else if (Math.min(reach[end], outer[end]) - Math.max(reach[start], outer[start]) <= 1) {
            return false;
          }
        }
        position = "static";
      }
      if (style.position === "absolute" || style.position === "fixed") position = style.position;
    }
    return true;
  }

  // An empty text input or code that a person is left to fill. A search box is
  // not one.
  const blank = (el) =>
    textTypes.includes(el.type) &&
    el.type !== "search" &&
    !markedSearch(el) &&
    !/(?<![a-z])search/i.test(ownText(el).replace(/([a-z])([A-Z])/g, "$1 $2")) &&
    value.get.call(el) === "" &&
    seen(el);

  // After a fill that was not submitted: the cursor goes on the first empty
  // input of the form, or on the last one filled if none is empty.
  function focus() {
    const { form, all } = realm.chosen;
    const inputs = allInputs();
    const next =
      inputs.find((el) => el.form === form && blank(el)) ??
      inputs.findLast((el) => all.includes(el));
    if (next) {
      next.scrollIntoView({ block: "center", inline: "nearest" });
      next.focus();
    }
    return {};
  }

  // Whether an input of this type would keep the value, as a number input does
  // not keep a word.
  function holds({ type }, v) {
    const probe = document.createElement("input");
    probe.type = type;
    value.set.call(probe, v);
    return value.get.call(probe) === v;
  }

  // Detects again and requires the elements chosen earlier.
  function recheck() {
    const got = detect();
    if (got.code) return got;
    return same(got)
      ? { limit: got.limit, least: got.least }
      : refuse("no_field", "the fields changed after they were detected; retry");
  }

  function same(got) {
    const chosen = realm.chosen;
    return (
      !got.absent &&
      got.form === chosen.form &&
      got.username === chosen.username &&
      got.passwords.length === chosen.passwords.length &&
      got.secrets.length === chosen.secrets.length &&
      got.secrets.every((el, i) => el === chosen.secrets[i]) &&
      got.named.length === chosen.named.length &&
      got.named.every((n, i) => {
        const before = chosen.named[i];
        return n.el === before.el && n.type === before.type && n.field.name === before.field.name;
      })
    );
  }

  // Each chosen element with what it is filled with.
  const parts = (got) => [
    [got.username, "username"],
    ...got.passwords.map((el) => [el, "password"]),
    ...(got.otp ?? []).map((el) => [el, "totp"]),
    ...got.named.map((n) => [n.el, n.field.name]),
  ];

  function shownBefore(got) {
    const before = parts(realm.chosen);
    return parts(got).every(([el, as]) => !el || before.some(([b, was]) => b === el && was === as));
  }

  // Notes a navigation that would replace the document, until it ends in this
  // one or the document goes.
  function watchLeaving() {
    const navigation = self.navigation;
    if (!navigation || realm.watched) return;
    realm.watched = true;
    listen(navigation, "navigate", (e) => {
      if (!e.destination.sameDocument && !e.hashChange && e.downloadRequest === null) {
        realm.leaving = true;
      }
    });
    const stayed = () => (realm.leaving = false);
    listen(navigation, "navigatesuccess", stayed);
    listen(navigation, "navigateerror", stayed);
  }

  // The page would register another password than the one stored.
  function tooShort() {
    if (!arg.only?.includes("new-password") || arg.password === undefined) return;
    const limits = realm.chosen.passwords.map((el) => el.maxLength);
    const short = limits.filter((max) => max >= 0 && max < arg.password.length);
    if (!short.length) return;
    return refuse(
      "no_field",
      `the site takes at most ${Math.min(...short)} characters; ` +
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
    const { current, passwords } = realm.chosen;
    const kept =
      passwords.every((el) => value.get.call(el) === arg.password) &&
      (!current || value.get.call(current) === arg.previous);
    if (unchanged && kept) return;
    clear();
    await settle();
    if (now.code) {
      return {
        ...now,
        message: `${now.message}; ${cleared()}`,
      };
    }
    if (unchanged) {
      return refuse("no_field", `the new password changed; ${cleared()}`);
    }
    // A retry fills them all only if the page keeps them once emptied.
    const again = detect();
    const more =
      !again.code &&
      !again.absent &&
      !same(again) &&
      realm.chosen.passwords.every((el) => again.passwords.includes(el));
    const retry = more ? "; retry to fill them all" : "";
    return refuse("no_field", `the password fields changed; ${cleared()}${retry}`);
  }

  function set(el, v) {
    value.set.call(el, v);
    el.dispatchEvent(new Event("input", { bubbles: true, composed: true }));
    el.dispatchEvent(new Event("change", { bubbles: true }));
  }

  const left = (els) => els.every((el) => !el.isConnected || value.get.call(el) === "");

  // What shows that the page took the values: the secrets, else what else was
  // filled.
  const sent = () => (realm.chosen.secrets.length ? realm.chosen.secrets : realm.chosen.all);

  // The inputs that hold a secret this fill has written and must not leave
  // behind, whichever they are: a password or a secret named field. None when
  // the fill writes neither. A weak password may also be the username, and what
  // an input held all along, as typed by the person, is no copy of it.
  const holding = () => {
    const { written, wrote, before } = realm.chosen;
    if (!written) return [];
    return allInputs().filter((el) => {
      const v = value.get.call(el);
      return written.includes(v) && (wrote.has(el) || before.get(el) !== v);
    });
  };

  // An input a new password could go into, as a page replacing one would show.
  const takesNew = (el) =>
    el.type !== "hidden" &&
    shown(el) &&
    (asksForNew(el) ||
      (el.type === "password" &&
        !maskedCode(el) &&
        !autocomplete(el).some((t) => t === "current-password" || t === "one-time-code")));

  // Whether the page put another password input in place of a filled one.
  const replaced = () =>
    realm.chosen.passwords.some((el) => !el.isConnected) &&
    allInputs().some(
      (el) =>
        el.type === "password" && !realm.chosen.before.has(el) && !maskedCode(el) && shown(el),
    );

  // Whether the page has submitted before acred did. Fields gone or empty show
  // it, but a secret may only have moved to another input.
  function selfSubmitted() {
    const { submitted, fresh } = realm.chosen;
    if (submitted) return true;
    // A form that sets a password is not one to send itself as it is written:
    // one that only went away was not filled.
    if (arg.sets) return false;
    if (!left(sent()) || holding().length) return false;
    return fresh === undefined ? !replaced() : !allInputs().some(takesNew);
  }

  // Whether the TOTP code is still in the page: whole in an input, or spelt by
  // the boxes of a split one, those filled and any new ones.
  const holdsCode = () => {
    const { code, wrote, before, otp } = realm.chosen;
    if (!code) return false;
    const inputs = allInputs();
    const whole = (el) => value.get.call(el) === code && (wrote.has(el) || before.get(el) !== code);
    const boxes = inputs.filter((el) => otp.includes(el) || (!before.has(el) && isBox(el)));
    return (
      inputs.some(whole) ||
      (otp.length > 1 &&
        boxes
          .map((el) => value.get.call(el))
          .join("")
          .includes(code))
    );
  };

  // What to say after clear().
  const cleared = () => {
    const back = holding();
    if (!back.length) {
      return realm.chosen.wrote?.size ? "the secret fields were cleared" : "no secret was written";
    }
    const fresh = back.every((el) => value.get.call(el) === realm.chosen.fresh);
    let what = "a secret value";
    if (fresh) what = "the new password";
    return `the page put ${what} back, so it is still in the page`;
  };

  // Empties the inputs this fill put a secret in, and those holding a copy. A
  // chosen input it has not reached may hold what the person typed.
  function clear() {
    const { wrote = new Set(), code, before, otp } = realm.chosen;
    // A click that is still to come would send the form without the values.
    realm.chosen.emptied = true;
    // A page may copy a code, or replace its input.
    const codes = code
      ? allInputs().filter((el) => value.get.call(el) === code && before.get(el) !== code)
      : [];
    // A page may render new boxes for a split code, which keep its digits.
    const boxes =
      code && otp.length > 1 && otp.some((el) => wrote.has(el) && !el.isConnected)
        ? allInputs().filter((el) => {
            const v = value.get.call(el);
            // Also one the page has locked while it checks: it shows the digit.
            return !before.has(el) && isBox(el) && shown(el) && v !== "" && code.includes(v);
          })
        : [];
    // An input the page took out may be put back, so it is emptied too.
    for (const el of new Set([...wrote, ...holding(), ...codes, ...boxes])) {
      if (value.get.call(el) !== "") set(el, "");
    }
    return {};
  }

  function fill() {
    // The clearing of a fill that was given up must win over it, whichever of
    // the two arrives first.
    if (realm.chosen.emptied) return refuse("no_field", "the fill was given up");
    const changed = recheck();
    if (changed.code) return changed;
    const chosen = realm.chosen;
    const created = arg.only?.includes("new-password");
    const long = tooShort();
    if (long) return long;
    realm.leaving = false;
    watchLeaving();
    const values = new Map((arg.named ?? []).map((f) => [f.name, f.value]));
    const secrets = chosen.named.filter((n) => n.field.secret).map((n) => values.get(n.field.name));
    if (created) chosen.fresh = arg.password;
    if (chosen.passwords.length) secrets.push(arg.password);
    if (chosen.current) secrets.push(arg.previous);
    if (secrets.length) chosen.written = secrets;
    chosen.code = arg.code;
    chosen.before = new Map(allInputs().map((el) => [el, value.get.call(el)]));
    if (chosen.username) chosen.before.set(chosen.username, arg.username);
    for (const { field, el } of chosen.named) {
      if (!field.secret) chosen.before.set(el, values.get(field.name));
    }
    chosen.wrote = new Set();
    const put = (el, v) => {
      chosen.wrote.add(el);
      set(el, v);
    };
    // A handler for an earlier field may have changed a later one, so each
    // named field's type is checked again as it is set.
    const setNamed = (secret) =>
      chosen.named
        .filter((n) => n.field.secret === secret)
        .every(({ field, el, type }) => {
          if (el.type !== type) return false;
          (secret ? put : set)(el, values.get(field.name));
          return true;
        });
    const moved = () => {
      clear();
      return settle().then(() => refuse("no_field", `a field changed; ${cleared()}; try again`));
    };
    if (chosen.form) listen(chosen.form, "submit", () => (chosen.submitted = true), true);
    if (chosen.username && arg.username !== undefined) set(chosen.username, arg.username);
    if (!setNamed(false)) return moved();
    if (chosen.current) {
      if (chosen.current.type !== "password") {
        return refuse("no_field", "the password field changed while filling; retry");
      }
      put(chosen.current, arg.previous);
    }
    for (const el of chosen.passwords) {
      // A handler for an earlier field may have changed this one.
      const current = created && autocomplete(el).includes("current-password");
      if (el.type !== "password" || current) {
        if (!created) return refuse("no_field", "the password field changed while filling; retry");
        clear();
        return settle().then(() => refuse("no_field", `the new password changed; ${cleared()}`));
      }
      // Into an input of the page, and not one that has gone already.
      if (arg.sets && el.isConnected) chosen.placed = true;
      put(el, arg.password);
    }
    if (!setNamed(true)) return moved();
    if (arg.code !== undefined) {
      const split = chosen.otp.length > 1;
      chosen.otp.forEach((el, i) => put(el, split ? arg.code[i] : arg.code));
    }
    const checked = created || chosen.named.length > 0;
    if (selfSubmitted()) return { submitted: true };
    // After signing in: refuses, having cleared the password, if its input is
    // gone with nothing submitted.
    const swapped = async () => {
      if (selfSubmitted() || chosen.passwords.every((el) => el.isConnected)) return;
      clear();
      await settle();
      return refuse("no_field", `the password field changed; ${cleared()}`);
    };
    if (!checked) return swapped().then((refusal) => refusal ?? { submitted: false });
    // A page may format a value that is not secret, as with dashes in an account
    // ID, and it still holds it.
    const bare = (text) => text.toLowerCase().replace(/[^\p{L}\p{N}]/gu, "");
    const keeps = ({ field, el }) => {
      const want = values.get(field.name);
      const has = value.get.call(el);
      return has === want || (!field.secret && bare(want) !== "" && bare(has) === bare(want));
    };
    // After named fields were written: refuses, having cleared the secret
    // fields, unless their inputs are still there holding the values.
    const lost = async () => {
      if (selfSubmitted()) return;
      const gone = chosen.named.filter(
        (n) => !n.el.isConnected || (n.field.secret && n.el.type !== n.type) || !keeps(n),
      );
      if (!gone.length) return;
      clear();
      await settle();
      return refuse(
        "no_field",
        `the page changed a field; ${cleared()}`,
        gone.map((n) => n.el),
      );
    };
    // The submit checks again, after any wait for its button.
    chosen.verify = async () => (await (created ? verify() : swapped())) ?? lost();
    return settle()
      .then(chosen.verify)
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
        const refusal = refuse(
          "submit_blocked",
          back
            ? `the form is not complete; ${cleared()}`
            : "the form is not complete. Finish it, then fill again",
          [],
          back ? undefined : "no submit was seen, and any secret fields were cleared",
        );
        // Whether what was written is still there to be sent.
        return { ...refusal, kept: back || !realm.chosen.secrets.length };
      }
      return back ? refuse("no_field", `the form was submitted, but ${cleared()}`) : {};
    };
    return realm.chosen.written === undefined ? report() : settle().then(report);
  }

  async function submit() {
    const { form } = realm.chosen;
    const giveUp = async (why) => {
      // A person is left the values to send, unless an input shows a secret.
      const exposed = realm.chosen.named.some((n) => n.field.secret && n.el.type !== "password");
      // A page that redrew the form may have dropped them.
      const stays = () =>
        holding().length > 0 ||
        holdsCode() ||
        parts(realm.chosen).every(
          ([el]) => !el || (getter(Node, "isConnected").call(el) && value.get.call(el) !== ""),
        );
      if (arg.person && !exposed && stays()) return { unsent: true };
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
          if (realm.chosen.emptied) return;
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

  // Whether a frame that seen passes is also not inert, has more than nearly no
  // size on the screen, transforms counted, and no inset clips it all away.
  function reachable(frame) {
    const boxOf = (node) => Element.prototype.getBoundingClientRect.call(node);
    const { width, height } = boxOf(frame);
    if (width <= 1 || height <= 1) return false;
    const parentOf = getter(Node, "parentElement");
    for (let node = frame; node; node = parentOf.call(node) ?? rootOf(node).host) {
      if (Element.prototype.hasAttribute.call(node, "inert")) return false;
      const inset = getComputedStyle(node).clipPath.match(/^inset\(([^)]*?)(?: round [^)]*)?\)/);
      if (!inset) continue;
      const box = boxOf(node);
      const [top, right = top, bottom = top, left = right] = inset[1].split(" ");
      const length = (side, of) =>
        side.endsWith("%") ? (parseFloat(side) / 100) * of : parseFloat(side);
      if (length(left, box.width) + length(right, box.width) >= box.width - 1) return false;
      if (length(top, box.height) + length(bottom, box.height) >= box.height - 1) return false;
    }
    return true;
  }

  // The places among this document's frames of those that a person can see, and
  // of the remembered one while it is among them. A browser counts no frame that
  // is in a shadow root.
  function frames() {
    const shown = [];
    const sites = [];
    let at = -1;
    for (const el of document.querySelectorAll("iframe")) {
      for (let i = 0; i < window.length; i++) {
        if (window[i] !== el.contentWindow) continue;
        if (i === arg.keep) realm.kept = el;
        if (!seen(el) || !reachable(el)) continue;
        shown.push(i);
        const web = !el.hasAttribute("srcdoc") && /^https?:/.test(el.src) && URL.canParse(el.src);
        sites.push(web ? new URL(el.src).origin : "");
        if (el === realm.kept) at = i;
      }
    }
    return { shown, sites, at };
  }

  // The place of this document's window among the frames of the main frame, or
  // -1 if it is not directly in it.
  function place() {
    if (window !== window.top && window.parent === window.top) {
      for (let i = 0; i < window.parent.length; i++) {
        if (window.parent[i] === window) return i;
      }
    }
    return -1;
  }

  switch (op) {
    case "origin":
      return { origin: self.origin };
    case "frames":
      return frames();
    case "place":
      return { index: place(), web: /^https?:$/.test(location.protocol) };
    case "detect": {
      const got = detect();
      if (got.code || got.absent) return got;
      // A later step of a sign-in is not one while it shows only what the last
      // one filled, in the same document.
      if (arg.next && realm.chosen && shownBefore(got)) {
        return { filled: got.filled, stale: true };
      }
      realm.chosen = got;
      return { filled: got.filled, more: got.more, limit: got.limit, least: got.least };
    }
    case "ready":
      return { loading: document.readyState !== "complete", leaving: Boolean(realm.leaving) };
    case "check": {
      const got = recheck();
      return got.code ? got : (tooShort() ?? got);
    }
    // A refusal says whether a new password had been put into the page.
    case "fill":
      return Promise.resolve(fill()).then((got) =>
        got?.code ? { ...got, placed: Boolean(realm.chosen.placed) } : got,
      );
    case "submit":
      return submit();
    case "focus":
      return focus();
    case "left":
      // Without a secret there is nothing to wait for unless the submit looks
      // blocked.
      return { left: left(sent()) || (!realm.chosen.secrets.length && !blocked()) };
    case "clear":
      // Without tell, the wait after a submit ran out, and the answer says
      // whether the fill failed. With it, the fill has failed already, and the
      // answer says whether a secret is left.
      if (!arg.tell) return giveUpWaiting();
      // A submit seen by a page that stopped answering may still be on its way.
      if (arg.unanswered && realm.chosen.submitted) return { kept: true };
      clear();
      return settle().then(() => ({ kept: holding().length > 0 || holdsCode() }));
  }
}
