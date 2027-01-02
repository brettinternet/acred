//go:build browser

// These tests run the page script in headless Chrome: task test:browser.
package fill_test

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/chrometest"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/totp"
	"github.com/brettinternet/acred/internal/vault"
)

const (
	username = "ann@example.com"
	password = "correct horse" // gitleaks:allow (test fixture)
)

const creds = `<input name="email" type="email"><input name="pw" type="password">`

const (
	newPassword = `<input type="password" name="pw" autocomplete="new-password">`
	newAgain    = `<input type="password" name="again" autocomplete="new-password">`
	register    = `<form method="post" action="/done"><input name="email" type="email">`
)

const otpBox = `<input maxlength="1" name="d" autocomplete="one-time-code">`

// onPIN runs script once, when the PIN is written.
func onPIN(script string) string {
	return `<script>document.querySelector("[name=pin]").addEventListener("change", (e) => {` + script +
		`}, {once: true});</script>`
}

var pages = map[string]string{
	"login": `<form method="post" action="/done">` + creds + `<button name="action" value="signin">Sign in</button></form>`,

	"identifier": `<form method="post" action="/done"><input name="q" aria-label="Search">
		<label>Username <input name="u"></label><button>Next</button></form>`,

	"search": `<form method="post" action="/done"><input type="text" name="q" placeholder="Search"><button>Go</button></form>`,

	"shadow": `<div id="host"></div><script>
		const root = document.getElementById("host").attachShadow({mode: "open"});
		root.innerHTML = '<form method="post" action="/done">` + creds + `<button>Sign in</button></form>';
	</script>`,

	"split": `<form method="post" action="/done">` + strings.Repeat(otpBox, 6) + `<button>Verify</button></form>`,

	"otp": `<form method="post" action="/done"><input name="zipcode"><input name="otp" inputmode="numeric" maxlength="6">
		<input type="submit" value="Verify"></form>`,

	"buttonless": `<form method="post" action="/done">` + creds + `</form>`,

	"formless": creds + `<button>Sign in</button>`,

	"two-passwords": `<form><input type="password"><input type="password"></form>`,

	"new-password": `<form method="post" action="/done">` + creds +
		`<input name="next" type="password" autocomplete="new-password"><button>Change</button></form>`,

	// The default button is enabled by the input; the later one is never the one.
	"disabled-button": `<form method="post" action="/done">` + creds + `
		<button id="go" name="action" value="signin" disabled>Sign in</button>
		<button name="action" value="google">Google</button></form><script>
		document.querySelector("[name=pw]").addEventListener("input",
			() => setTimeout(() => go.disabled = false, 200));
	</script>`,

	"stays-disabled": `<form method="post" action="/done">` + creds + `<button disabled>Sign in</button></form>`,

	"self-submit": `<form method="post" action="/done">` + creds + `<button name="action" value="clicked">Sign in</button></form><script>
		document.querySelector("[name=pw]").addEventListener("input", (e) => e.target.form.requestSubmit());
	</script>`,

	"alert-on-submit": `<form>` + creds + `<button>Sign in</button></form><script>
		document.forms[0].addEventListener("submit", (e) => { e.preventDefault(); alert("wrong password"); });
	</script>`,

	"alert-on-input": `<form>` + creds + `<button>Sign in</button></form><script>
		document.querySelector("[name=pw]").addEventListener("input", () => alert("caps lock"));
	</script>`,

	"required-checkbox": `<form method="post" action="/done">` + creds +
		`<input type="checkbox" name="terms" required><button>Sign in</button></form>`,

	// The invalid control is outside the form element, and there is no button.
	"required-outside": `<form id="f" method="post" action="/done">` + creds + `</form>
		<input type="checkbox" name="terms" form="f" required>`,

	// The page validates for itself and signs in by script, despite the
	// unchecked box.
	"script-signin": `<form>` + creds + `<input type="checkbox" required><button>Sign in</button></form><script>
		const form = document.forms[0];
		form.querySelector("button").addEventListener("click", async (e) => {
			e.preventDefault();
			form.checkValidity();
			await fetch("/done", {method: "POST", body: new URLSearchParams(new FormData(form))});
			form.elements.pw.value = "";
		});
	</script>`,

	"delayed-submit": `<form method="post" action="/done">` + creds +
		`<input type="checkbox" required><button>Sign in</button></form><script>
		document.querySelector("button").addEventListener("click", (e) => {
			e.preventDefault();
			setTimeout(() => document.forms[0].requestSubmit(), 100);
		});
	</script>`,

	"identifier-alert": `<form><input name="u" autocomplete="username"><button>Next</button></form><script>
		document.forms[0].addEventListener("submit", (e) => { e.preventDefault(); alert("unknown user"); });
	</script>`,

	// Signed in by script, the page reveals its next step in the same form.
	"next-step": `<form>` + creds + `<button>Sign in</button></form><script>
		const form = document.forms[0];
		form.querySelector("button").addEventListener("click", async (e) => {
			e.preventDefault();
			await fetch("/done", {method: "POST", body: new URLSearchParams(new FormData(form))});
			form.insertAdjacentHTML("beforeend", '<input name="otp" required>');
		});
	</script>`,

	"identifier-hidden-required": `<form><input name="u" autocomplete="username">
		<input type="password" required hidden><button>Next</button></form><script>
		document.querySelector("button").addEventListener("click", (e) => e.preventDefault());
	</script>`,

	// Named fields shadow the form properties the page script reads.
	"shadowed-names": `<form method="post" action="/done">` + creds + `
		<input type="hidden" name="getRootNode"><input type="hidden" name="isConnected">
		<input type="hidden" name="addEventListener"><input type="hidden" name="elements"><button>Sign in</button></form>`,

	"combined": `<form method="post" action="/done">` + creds + `
		<input name="otp" autocomplete="one-time-code"><button>Sign in</button></form>`,

	"combined-mfa": `<form method="post" action="/done">` + creds + `<input name="mfa"><button>Sign in</button></form>`,

	"signup": `<form method="post" action="/done"><input name="email" type="email">
		<input name="invite_code"><input name="pw" type="password" autocomplete="new-password">
		<input name="again" type="password" autocomplete="new-password"><button>Sign up</button></form>`,

	"invite": `<form method="post" action="/done"><input name="u" autocomplete="username">
		<input name="pw" type="password"><input name="invite_code"><button>Sign in</button></form>`,

	"company": `<form method="post" action="/done"><input name="email" type="email">
		<input name="company_code"><button>Next</button></form>`,

	"code-and-email": `<form method="post" action="/done"><input name="otp"><button>Verify</button></form>
		<form method="post" action="/done"><input name="email" type="email"><button>Subscribe</button></form>`,

	"plain-code-and-email": `<form method="post" action="/done"><input name="code"><button>Verify</button></form>
		<form method="post" action="/done"><input name="email" type="email"><button>Subscribe</button></form>`,

	"signin-and-promo": `<form method="post" action="/done">` + creds + `<button>Sign in</button></form>
		<form><input name="code"></form>`,

	"confirm": `<form method="post" action="/done"><input name="pw" type="password"><button>Confirm</button></form>`,

	"login-code": `<form method="post" action="/done"><input name="login_code"><button>Verify</button></form>`,

	"signup-shown": `<form method="post" action="/done"><input name="email" type="email">
		<input name="pw" autocomplete="new-password"><button>Sign up</button></form>`,

	"login-and-code": `<form method="post" action="/done">` + creds + `<button>Sign in</button></form>
		<form method="post" action="/done"><input name="otp"><button>Verify</button></form>`,

	"marked-username": `<form method="post" action="/done"><input name="mfa-username" autocomplete="username">
		<input name="pw" type="password"><button>Sign in</button></form>`,

	"invite-boxes": `<form method="post" action="/done">` + creds +
		`<fieldset><legend>Invite code</legend>` + strings.Repeat(`<input maxlength="1" name="b">`, 6) +
		`</fieldset><button>Sign in</button></form>`,

	"plain-boxes": `<form method="post" action="/done">` + creds +
		strings.Repeat(`<input maxlength="1" name="b">`, 6) + `<button>Sign in</button></form>`,

	"handle-and-invite": `<form method="post" action="/done"><input name="handle"><input name="invite_code">
		<button>Next</button></form>`,

	"masked-code": `<form method="post" action="/done"><input name="loginOTP" type="password"><button>Verify</button></form>`,

	"rootpassword": `<form method="post" action="/done"><input name="email" type="email">
		<input name="rootpassword" type="password"><button>Sign in</button></form>`,

	// The confirmation is not marked, or the new password is not yet usable.
	"signup-confirm": `<form method="post" action="/done"><input name="email" type="email">
		<input name="pw" type="password" autocomplete="new-password"><input name="confirm" type="password">
		<button>Sign up</button></form>`,

	"signup-locked": `<form method="post" action="/done"><input name="email" type="email">
		<input name="pw" type="password" autocomplete="new-password" disabled><button>Sign up</button></form>`,

	"signin-and-signup": `<form method="post" action="/done">` + creds + `<button>Sign in</button></form>
		<form><input type="password" autocomplete="new-password"></form>`,

	"hidden-signup-view": creds + `<input type="password" autocomplete="new-password" hidden>`,

	"register": register + newPassword + newAgain + `<button>Sign up</button></form>`,

	"register-unmarked": register + `<input name="pw" type="password"><input name="again" type="password">
		<button>Sign up</button></form>`,

	"register-single": register + `<input name="pw" type="password"><button>Sign up</button></form>`,

	// The last is a masked code, and no confirmation.
	"register-code": register + `<input name="pw" type="password"><input name="loginOTP" type="password">
		<button>Sign up</button></form>`,

	"register-short": register + newPassword + `<input type="password" name="again" maxlength="8"
		autocomplete="new-password"><button>Sign up</button></form>`,

	// The page drops the space in the test password.
	"register-strips": register + newPassword + newAgain + `<button>Sign up</button></form><script>
		document.querySelector("[name=again]").addEventListener("input",
			(e) => e.target.value = e.target.value.replace(" ", ""));
	</script>`,

	// The page empties the confirmation alone, as an anti-paste handler does.
	"register-unpasted": register + newPassword + newAgain + `<button>Sign up</button></form><script>
		document.querySelector("[name=again]").addEventListener("input", (e) => e.target.value = "");
	</script>`,

	// The confirmation cannot be filled yet, or the two new password inputs.
	"register-locked-again": register + newPassword + `<input type="password" name="again"
		autocomplete="new-password" disabled><button>Sign up</button></form>`,

	// The confirmation appears once the first input has a value.
	"register-revealed": `<input name="email" type="email"><input name="pw" type="password">
		<input name="again" type="password" hidden><script>
		document.querySelector("[name=pw]").addEventListener("input",
			() => queueMicrotask(() => document.querySelector("[name=again]").hidden = false));
	</script>`,

	// The confirmation comes with the next frame, or before 50ms where none is
	// drawn in time, as on a busy computer: what a fill waits for.
	"register-added": `<input name="email" type="email">` + newPassword + `<script>
		document.querySelector("[name=pw]").addEventListener("input", (e) => {
			const add = () => {
				if (!document.querySelector("[name=again]")) e.target.insertAdjacentHTML("afterend", '` +
		`<input type="password" name="again" autocomplete="new-password">');
			};
			requestAnimationFrame(add);
			setTimeout(add, 40);
		});
	</script>`,

	// The confirmation arrives while the submit button is still disabled, and
	// none does when the refused fill empties the input.
	"register-added-late": register + newPassword + `<button disabled>Sign up</button></form><script>
		document.querySelector("[name=pw]").addEventListener("input", (e) => setTimeout(() => {
			e.target.insertAdjacentHTML("afterend", '<input type="password" name="again">');
			document.querySelector("button").disabled = false;
		}, 200), { once: true });
	</script>`,

	"register-turns-shown": register + newPassword + `<button>Sign up</button></form><script>
		document.querySelector("[name=pw]").addEventListener("input", (e) => e.target.type = "text");
	</script>`,

	// The confirmation turns into the current password's input before its turn.
	"register-turns-current": register + newPassword + newAgain + `</form><script>
		document.querySelector("[name=pw]").addEventListener("input",
			() => document.querySelector("[name=again]").autocomplete = "current-password");
		document.querySelector("[name=again]").addEventListener("input",
			() => document.querySelector("[name=saw]").value = "written");
	</script><input name="saw" readonly>`,

	"confirmation-shown": register + `<input name="pw" type="password"><input name="confirm_password">
		<button>Sign up</button></form>`,

	"confirmation-outside": register + newPassword + `<button>Sign up</button></form>
		<input type="password" name="c" placeholder="Re-enter password">`,

	"register-beside-login": `<form><input name="u"><input name="lp" type="password"></form>` +
		register + newPassword + `<button>Sign up</button></form>`,

	"formless-two": `<input name="email" type="email"><input name="lp" type="password">
		<input name="email2" type="email"><input name="pw" type="password">`,

	"register-fullname": register + `<input name="fullname"><input name="pw" type="password">
		<button>Sign up</button></form>`,

	"change-half-marked": `<form><input type="password" autocomplete="current-password">
		<input type="password"></form>`,

	"register-short-code": register + `<input type="password" name="pw" maxlength="8">
		<input name="otp"></form>`,

	"register-shown-code": register + `<input name="pw" autocomplete="new-password"><input name="otp"></form>`,

	// The input is replaced as it is filled: by a copy that shows the value, by
	// an empty one, and by one that keeps the value hidden.
	"replaced-shown": register + newPassword + `</form><script>
		document.addEventListener("input", (e) => {
			const old = e.target;
			if (old.name !== "pw" || old.type !== "password" || !old.value) return;
			const copy = old.cloneNode();
			copy.type = "text";
			copy.removeAttribute("autocomplete"); // no longer looks like a new password
			copy.value = old.value;
			old.replaceWith(copy);
		});
	</script>`,

	"replaced-empty": register + newPassword + `</form><script>
		document.addEventListener("input", (e) => {
			if (e.target.name !== "pw" || !e.target.value) return;
			const copy = e.target.cloneNode();
			copy.value = "";
			e.target.replaceWith(copy);
		});
	</script>`,

	// The same when signing in, where nothing was submitted either.
	"signin-replaced-shown": `<form method="post" action="/done">` + creds + `<button>Sign in</button></form><script>
		document.querySelector("[name=pw]").addEventListener("input", (e) => {
			const copy = e.target.cloneNode();
			copy.type = "text";
			copy.value = e.target.value;
			e.target.replaceWith(copy);
		});
	</script>`,

	"signin-replaced-named": `<form method="post" action="/done"><input name="account">` + creds + `</form><script>
		document.querySelector("[name=pw]").addEventListener("input", (e) => {
			const copy = e.target.cloneNode();
			copy.type = "text";
			copy.value = e.target.value;
			e.target.replaceWith(copy);
		});
	</script>`,

	"signin-replaced-empty": `<form method="post" action="/done">` + creds + `<button>Sign in</button></form><script>
		document.querySelector("[name=pw]").addEventListener("input", (e) => e.target.replaceWith(e.target.cloneNode()));
	</script>`,

	// The page signs in by script as the password is filled, with no submit event.
	"input-signin-removed": `<form>` + creds + `<button>Sign in</button></form><script>
		const form = document.forms[0];
		form.querySelector("[name=pw]").addEventListener("input", () => {
			fetch("/done", {method: "POST", body: new URLSearchParams(new FormData(form))});
			form.replaceWith("Signing in");
		});
	</script>`,

	"input-signin-emptied": `<form><input type="hidden" name="realm" value="admin">` + creds +
		`<button>Sign in</button></form><script>
		const form = document.forms[0];
		form.querySelector("[name=pw]").addEventListener("input", (e) => {
			if (!e.target.value) return;
			fetch("/done", {method: "POST", body: new URLSearchParams(new FormData(form))});
			e.target.value = "";
		});
	</script>`,

	"replaced-one": register + newPassword + newAgain + `</form><script>
		document.querySelector("[name=pw]").addEventListener("input", (e) => {
			const copy = e.target.cloneNode();
			copy.value = e.target.value;
			e.target.replaceWith(copy);
		});
	</script>`,

	"self-submit-removed": register + newPassword + `<button>Sign up</button></form><script>
		const form = document.forms[0];
		form.querySelector("[name=pw]").addEventListener("input", () => form.requestSubmit());
		form.addEventListener("submit", (e) => {
			e.preventDefault();
			fetch("/done", {method: "POST", body: new URLSearchParams(new FormData(form))});
			form.remove();
		});
	</script>`,

	// A confirmation appears, and the input takes its value back when emptied.
	"restored": `<input name="email" type="email">` + newPassword + `<script>
		let saved = "";
		document.querySelector("[name=pw]").addEventListener("input", (e) => {
			if (!e.target.value) return void (e.target.value = saved);
			saved = e.target.value;
			e.target.insertAdjacentHTML("afterend", '<input type="password" name="again">');
		});
	</script>`,

	// The page puts the password back a moment after it is cleared, once the
	// wait after the submit has given up.
	"restored-after-submit": `<form>` + newPassword + `<button>Sign up</button></form><script>
		document.forms[0].addEventListener("submit", (e) => e.preventDefault());
		let saved = "";
		document.querySelector("[name=pw]").addEventListener("input", (e) => {
			if (e.target.value) saved = e.target.value;
			else setTimeout(() => e.target.value = saved, 0);
		});
	</script>`,

	// A controlled input that does not take an empty value writes the code back
	// while the form is hidden, after a sign-in that worked.
	"code-kept-hidden": `<form><input name="otp" autocomplete="one-time-code"><button>Verify</button></form><script>
		const input = document.querySelector("[name=otp]");
		let code = "";
		input.addEventListener("input", () => input.value = code = input.value || code);
		document.forms[0].addEventListener("submit", (e) => {
			e.preventDefault();
			fetch("/done", {method: "POST", body: new URLSearchParams(new FormData(e.target))})
				.then(() => e.target.style.display = "none");
		});
	</script>`,

	// The registration form goes, leaving the header's login.
	"register-removed": `<form><input name="lp" type="password"></form>` + register + newPassword + `</form><script>
		document.querySelector("[name=pw]").addEventListener("input", () => document.forms[1].remove());
	</script>`,

	"change-locked": `<form><input type="password"><input type="password" disabled>
		<input type="password" disabled></form>`,

	"confirmation-marked": register + `<input name="pw" type="password">` + newAgain +
		`<button>Sign up</button></form>`,

	// The new password cannot be filled yet, so the other is the current one.
	"new-locked": `<form><input name="old" type="password">
		<input type="password" autocomplete="new-password" disabled></form>`,

	"change": `<form><input type="password"><input type="password"><input type="password"></form>`,

	"change-marked": `<form method="post" action="/done">
		<input name="old" type="password" autocomplete="current-password">` + newPassword + newAgain +
		`<button>Change</button></form>`,

	// Signing in refuses a form that holds a new password, shown or not.
	"hidden-new-in-signin": `<form method="post" action="/done">` + creds +
		`<input type="password" autocomplete="new-password" hidden><button>Sign in</button></form>`,

	// And a page whose only password, in any form, is a new one.
	"new-elsewhere": `<form method="post" action="/done"><input name="email" type="email"><button>Next</button></form>
		<form><input type="password" autocomplete="new-password"></form>`,

	"keeps-value": `<form>` + creds + `<button>Sign in</button></form><script>
		document.forms[0].addEventListener("submit", (e) => e.preventDefault());
	</script>`,

	// A third input before the username, named by its label.
	"three-fields": `<form method="post" action="/done"><label>Account ID <input name="acct"></label>
		<input name="username">` + `<input name="pw" type="password"><button>Sign in</button></form>`,

	"account-step": `<form method="post" action="/done"><input name="account">
		<input type="checkbox" name="remember"><button>Next</button></form>`,

	"account-twice": `<form method="post" action="/done"><input name="account"><input aria-label=" Account ">
		<button>Next</button></form>`,

	"settings": `<form method="post" action="/done"><input name="display_name"><input name="company">
		<label for="k">API key</label><input id="k" name="key" type="password"><textarea name="bio"></textarea>
		<button>Save</button></form>`,

	"account-search": `<form method="post" action="/done"><input type="search" name="account"><button>Go</button></form>`,

	"account-role-search": `<form method="post" action="/done" role="search"><input name="account">
		<button>Go</button></form>`,

	"account-elsewhere": `<form method="post" action="/done">` + creds + `<button>Sign in</button></form>
		<form><input name="account"></form>`,

	// The page keeps what it was given.
	"keeps-pin": `<form>` + creds + `<input name="pin" type="tel"><button>Sign in</button></form><script>
		document.forms[0].addEventListener("submit", (e) => e.preventDefault());
	</script>`,

	"pin-step": `<form method="post" action="/done"><input name="pin" type="password"><button>Next</button></form>`,

	// Writing the username shows the PIN as typed, after the fields were checked.
	"pin-turns-text": `<form method="post" action="/done">` + creds + `<input name="pin" type="password">
		<button>Sign in</button></form><script>
		document.querySelector("[name=email]").addEventListener("input",
			() => document.querySelector("[name=pin]").type = "text");
	</script>`,

	// And here replaces the input, leaving the new one empty.
	"account-replaced": `<form method="post" action="/done">` + creds + `<input name="account">
		<button>Sign in</button></form><script>
		document.querySelector("[name=email]").addEventListener("input", () => {
			const old = document.querySelector("[name=account]");
			setTimeout(() => old.replaceWith(Object.assign(document.createElement("input"), {name: "account"})));
		});
	</script>`,

	// The page shows an account ID in groups.
	"account-dashed": `<form method="post" action="/done">` + creds + `<label>Account ID <input name="acct"></label>
		<button>Sign in</button></form><script>
		document.querySelector("[name=acct]").addEventListener("input",
			(e) => e.target.value = e.target.value.replace(/(.{4})(?=.)/g, "$1-"));
	</script>`,

	// The page replaces the PIN input, or shows it, once it is written.
	"pin-emptied": `<form method="post" action="/done">` + creds + `<input name="pin" type="password">
		<button>Sign in</button></form>` + onPIN(`e.target.replaceWith(Object.assign(
		document.createElement("input"), {name: "pin", type: "password"}))`),

	"pin-cloned": `<form method="post" action="/done">` + creds + `<input name="pin" type="password">
		<button>Sign in</button></form>` + onPIN(`e.target.replaceWith(e.target.cloneNode())`),

	"pin-cloned-shown": `<form method="post" action="/done">` + creds + `<input name="pin" type="password">
		<button>Sign in</button></form>` + onPIN(`const copy = e.target.cloneNode();
		copy.type = "text"; e.target.replaceWith(copy)`),

	"pin-shown": `<form method="post" action="/done">` + creds + `<input name="pin" type="password">
		<button>Sign in</button></form>` + onPIN(`e.target.type = "text"`),

	// Alone, the old input is gone as after a submit.
	"pin-step-cloned": `<form method="post" action="/done"><input name="pin" type="password">
		<button>Next</button></form>` + onPIN(`e.target.replaceWith(e.target.cloneNode())`),

	"register-pin": register + `<input name="pin" type="password">` + newPassword + newAgain +
		`<button>Sign up</button></form>` + onPIN(`e.target.replaceWith(e.target.cloneNode())`),

	"pin-number": `<form method="post" action="/done"><input name="account" type="number"><button>Next</button></form>`,

	"pin-current": `<form method="post" action="/done">
		<input name="pin" type="password" autocomplete="current-password"><button>Sign in</button></form>`,

	"code-word": `<form method="post" action="/done"><input name="code"><button>Verify</button></form>`,

	"code-marked": `<form method="post" action="/done"><input name="pin" autocomplete="one-time-code">
		<button>Verify</button></form>`,

	// Claiming the email must not make the token a verification code.
	"email-and-token": `<form method="post" action="/done"><input name="email" type="email">
		<input name="api_token"><button>Save</button></form>`,

	// Neither control is a search, and the second only shows a value.
	"key-settings": `<form method="post" action="/done"><label>API key <input type="password"></label>
		<label>Webhook <textarea>whsec_live_1</textarea></label><input name="elasticsearch_url">
		<button>Save</button></form>`,

	"key-readonly": `<form method="post" action="/done"><input name="workspace" readonly value="w">
		<label>API key <input type="password"></label><button>Save</button></form>`,

	"number-and-code": `<form method="post" action="/done"><input name="account" type="number">` + creds +
		`<input name="otp" autocomplete="one-time-code"><button>Sign in</button></form>`,

	"register-company": register + `<input name="company">` + newPassword + newAgain + `<button>Sign up</button></form>`,
}

// Beside a single new password input, another is its confirmation only if it
// says it repeats a password.
func TestRepeatedPasswordWords(t *testing.T) {
	words := map[string]bool{ // the other input's attributes: whether it refuses
		`aria-label="Confirm password"`:              true,
		`name="confirm_pw"`:                          true,
		`name="confirmNewPassword"`:                  true,
		`name="passwordConfirm"`:                     true,
		`name="passwordconfirm"`:                     true,
		`name="confirm_password1"`:                   true,
		`id="newpasswordconfirm"`:                    true,
		`name="repassword"`:                          true,
		`name="passconf"`:                            true,
		`name="cpassword"`:                           false,
		`name="password2"`:                           false,
		`name="confirmpassword"`:                     true,
		`placeholder="Re-enter passphrase"`:          true,
		`placeholder="Repeat"`:                       true,
		`aria-label="Confirm username"`:              false,
		`aria-label="Confirm e-mail"`:                false,
		`placeholder="verify you are human"`:         false,
		`name="store_type" id="storeType"`:           false,
		`placeholder="Software Enterprise Ltd"`:      false,
		`aria-label="Search again"`:                  false,
		`aria-label="Phone (we text you to verify)"`: false,

		`aria-label="Passwort bestätigen"`:                  true,
		`aria-label="PASSWORT BESTÄTIGEN"`:                  true,
		`aria-label="Bestätige dein Paßwort"`:               true,
		`placeholder="Passwortwiederholung"`:                true,
		`placeholder="Kennwort erneut eingeben"`:            true,
		`name="passwortWiederholen"`:                        true,
		`id="neuespasswortwiederholen2"`:                    true,
		`placeholder="Wiederholen"`:                         true,
		`aria-label="Confirmez votre mot de passe"`:         true,
		`placeholder="Saisir à nouveau le mot de passe"`:    true,
		`aria-label="Vérification du mot de passe"`:         true,
		`name="confirmation_mot_de_passe"`:                  true,
		`name="confirmationmotdepasse"`:                     true,
		`name="mdp_confirm"`:                                true,
		`aria-label="Confirma tu contraseña"`:               true,
		`placeholder="Vuelva a escribir la contraseña"`:     true,
		`id="confirmarContrasena"`:                          true,
		`aria-label="Repetir clave"`:                        true,
		`name="confirmarclave"`:                             true,
		`name="repetirclave"`:                               true,
		`aria-label="Vuelva a escribir su clave"`:           true,
		`aria-label="Confirmar clave de acceso"`:            true,
		`aria-label="Verificación de contraseña"`:           true,
		`aria-label="Verificación"`:                         false,
		`name="verificacion"`:                               false,
		`aria-label="Clave de verificación"`:                false,
		`aria-label="Clave de confirmación"`:                false,
		`aria-label="Verificación de clave"`:                true,
		`name="claveconfirmacion"`:                          false,
		`aria-label="Confirmar clave de verificación"`:      false,
		`aria-label="Passwort wiederholen"`:                 true,
		`aria-label="Confirmer le mot de passe"`:            true,
		`aria-label="Répétition du mot de passe"`:           true,
		`aria-label="Confirmar contraseña"`:                 true,
		`aria-label="Volver a escribir la contraseña"`:      true,
		`aria-label="Volver a introducir la contraseña"`:    true,
		`aria-label="Repetí tu contraseña"`:                 true,
		`aria-label="Repetición de contraseña"`:             true,
		`aria-label="Repetición de clave"`:                  true,
		`aria-label="Reingreso de contraseña"`:              true,
		`aria-label="Confirmación de clave"`:                true,
		`aria-label="Confirmación de la clave"`:             true,
		`aria-label="Confirmación de nueva clave"`:          true,
		`aria-label="Verificación de contraseña de acceso"`: true,
		`aria-label="Verificación de password"`:             true,
		`name="confirmacion_clave"`:                         true,
		`name="clave_confirmation"`:                         true,
		`name="verificacion_password"`:                      true,
		`name="passwordVerificacion"`:                       true,
		`aria-label="Clave de seguridad"`:                   false,
		`aria-label="Clave dinámica"`:                       false,
		`aria-label="Repetir e-mail"`:                       false,
		`aria-label="Password repetition"`:                  false,
		`aria-label="Código de verificación de contraseña"`: false,
		`name="clave_confirmacion"`:                         false,
		`aria-label="E-Mail bestätigen"`:                    false,
		`aria-label="PIN wiederholen"`:                      false,
		`aria-label="Pass-Nr. bestätigen"`:                  false,
		`aria-label="Passwort-Hinweis"`:                     false,
		`aria-label="Confirmer l'adresse e-mail"`:           false,
		`aria-label="Code de vérification"`:                 false,
		`aria-label="Confirmer la réponse de sécurité"`:     false,
		`aria-label="Confirmar correo" name="reemail"`:      false,
		`aria-label="Repetir código"`:                       false,
		`aria-label="Confirmar clave del producto"`:         false,
		`aria-label="Nombre del nuevo usuario"`:             false,
		`aria-label="Password verification code"`:           false,
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<!doctype html>" + newPassword + "<input " + r.URL.Query().Get("other") + ">"))
	}))
	t.Cleanup(server.Close)
	accounts := &vault.Service{Store: &vault.MemoryStore{}}
	err := accounts.Save(t.Context(), vault.Account{
		Alias: "site", Origins: []string{server.URL}, Password: password, CreatedVia: vault.CreatedViaCLI,
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	browser := chrometest.Start(t)
	filler := &fill.Filler{Browser: browser.Client, Accounts: accounts}
	for other, refused := range words {
		id := browser.OpenTab(t, server.URL+"/?other="+url.QueryEscape(other))
		_, err := filler.Fill(t.Context(), fill.Options{Alias: "site", Only: []string{"new-password"}, TargetID: id})
		if refused != acrederr.IsCode(err, acrederr.AmbiguousField) || !refused && err != nil {
			t.Errorf("beside %s: error = %v, want refused %v", other, err, refused)
		}
	}
}

func TestPageScript(t *testing.T) {
	for _, transport := range chrometest.Transports {
		t.Run(transport.Name, func(t *testing.T) { testPageScript(t, transport.Start) })
	}
}

func testPageScript(t *testing.T, start func(*testing.T) chrometest.Transport) {
	var mu sync.Mutex
	var posts []url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/done" {
			_ = r.ParseForm()
			mu.Lock()
			posts = append(posts, r.PostForm)
			mu.Unlock()
			_, _ = w.Write([]byte("<p>done</p>"))
			return
		}
		_, _ = w.Write([]byte("<!doctype html>" + pages[r.URL.Path[1:]]))
	}))
	t.Cleanup(server.Close)

	config, err := totp.Parse("JBSWY3DPEHPK3PXP")
	if err != nil {
		t.Fatal(err)
	}
	accounts := &vault.Service{Store: &vault.MemoryStore{}}
	err = accounts.Save(t.Context(), vault.Account{
		Alias: "site", Origins: []string{server.URL}, Username: username, Password: password,
		TOTP: &config, CreatedVia: vault.CreatedViaCLI,
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	err = accounts.Save(t.Context(), vault.Account{
		Alias: "no-password", Origins: []string{server.URL}, Username: username, CreatedVia: vault.CreatedViaCLI,
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	for alias, a := range map[string]vault.Account{
		"aws":      {Username: username, Password: password, Values: map[string]string{"account id": "123456789012"}},
		"field":    {Values: map[string]string{"account": "123456789012"}},
		"words":    {Values: map[string]string{"account": "not a number"}},
		"keys":     {Values: map[string]string{"company": "Acme, Inc."}, SecretValues: map[string]string{"API key": password}},
		"pin":      {Username: username, Password: password, SecretValues: map[string]string{"pin": "4321"}},
		"weak":     {Username: "admin", Password: "admin"}, // gitleaks:allow (test fixture)
		"plain-pw": {Username: username, Password: password, Values: map[string]string{"pw": "plain"}},
		"coded":    {TOTP: &config, Values: map[string]string{"code": "X1", "pin": "99"}},
		"uncoded":  {Values: map[string]string{"code": "X1"}},
		"mailed":   {TOTP: &config, Values: map[string]string{"email": username}},
		"worded":   {Username: username, Password: password, TOTP: &config, Values: map[string]string{"account": "A1"}},
		"double":   {Values: map[string]string{"acct": "1", "account id": "2"}},
	} {
		a.Alias, a.Origins, a.CreatedVia = alias, []string{server.URL}, vault.CreatedViaCLI
		if err := accounts.Save(t.Context(), a, false); err != nil {
			t.Fatal(err)
		}
	}
	browser := start(t)
	now := time.Unix(3_000_000, 0) // the start of a step, so no fill waits
	code := config.Code(now)

	form := func(pairs ...string) url.Values {
		v := url.Values{}
		for i := 0; i < len(pairs); i += 2 {
			v.Add(pairs[i], pairs[i+1])
		}
		return v
	}
	login := form("email", username, "pw", password)
	combined := form("email", username, "pw", password, "otp", code)
	all := []string{"username", "password", "totp"}
	totpOnly := []string{"totp"}
	yes, no := true, false
	signin := form("email", username, "pw", password, "action", "signin")
	both := []string{"username", "password"}
	fresh := []string{"new-password"}
	joining := []string{"username", "new-password"}
	joined := form("email", username, "pw", password, "again", password)

	tests := []struct {
		page      string
		name      string
		only      []string
		submit    *bool
		replace   bool   // the code input is replaced after it was detected
		alias     string // empty for "site"
		code      string // refusal, empty for success
		filled    []string
		submitted any        // details.submitted of page_unresponsive
		post      url.Values // what the server must receive
		values    []string   // what the inputs must hold afterwards
	}{
		{page: "login", filled: both, post: signin},
		{page: "identifier", filled: []string{"username"}, post: form("q", "", "u", username)},
		{page: "search", code: acrederr.NoField, values: []string{""}},
		{page: "shadow", filled: both, post: login},
		{page: "split", only: totpOnly, submit: &yes, filled: []string{"totp"}, post: url.Values{"d": strings.Split(code, "")}},
		{page: "otp", only: totpOnly, submit: &yes, filled: []string{"totp"}, post: form("zipcode", "", "otp", code)},
		{page: "buttonless", filled: both, post: login},
		{page: "formless", code: acrederr.NoSubmitControl, values: []string{"", ""}},
		{page: "formless", name: "no submit", submit: &no, filled: both, values: []string{username, password}},
		{page: "otp", name: "replaced while waiting", only: totpOnly, submit: &yes, replace: true,
			code: acrederr.NoField, values: []string{"", ""}},
		{page: "two-passwords", code: acrederr.AmbiguousField, values: []string{"", ""}},
		{page: "new-password", code: acrederr.NoField, values: []string{"", "", ""}},
		{page: "new-password", name: "named", only: []string{"password"}, submit: &yes,
			filled: []string{"password"}, post: form("email", "", "pw", password, "next", "")},
		{page: "invite-boxes", filled: both, post: url.Values{
			"email": {username}, "pw": {password}, "b": {"", "", "", "", "", ""}}},
		{page: "plain-boxes", filled: all, post: url.Values{
			"email": {username}, "pw": {password}, "b": strings.Split(code, "")}},
		{page: "handle-and-invite", code: acrederr.NoField, values: []string{"", ""}},
		{page: "masked-code", filled: totpOnly, post: form("loginOTP", code)},
		{page: "rootpassword", filled: both, post: form("email", username, "rootpassword", password)},
		{page: "signup-confirm", code: acrederr.NoField, values: []string{"", "", ""}},
		{page: "signup-locked", code: acrederr.NoField, values: []string{"", ""}},
		{page: "signin-and-signup", filled: both, post: login},
		{page: "hidden-signup-view", filled: both, values: []string{username, password, ""}, submit: &no},
		{page: "disabled-button", filled: both, post: signin},
		{page: "stays-disabled", code: acrederr.NoSubmitControl, values: []string{username, ""}},
		{page: "self-submit", filled: both, post: login},
		{page: "required-checkbox", code: acrederr.SubmitBlocked, values: []string{username, "", "on"}},
		{page: "required-outside", code: acrederr.SubmitBlocked, values: []string{username, "", "on"}},
		{page: "script-signin", filled: both, post: login},
		{page: "signin-replaced-shown", code: acrederr.NoField, values: []string{username, ""}},
		{page: "signin-replaced-shown", name: "no submit", submit: &no, code: acrederr.NoField, values: []string{username, ""}},
		{page: "signin-replaced-empty", code: acrederr.NoField, values: []string{username, ""}},
		{page: "signin-replaced-named", alias: "worded", submit: &no, code: acrederr.NoField,
			values: []string{"A1", username, ""}},
		{page: "input-signin-removed", filled: both, post: login},
		// The password is also the username, and a value the page came with.
		{page: "input-signin-emptied", alias: "weak", filled: both,
			post: form("realm", "admin", "email", "admin", "pw", "admin"), values: []string{"admin", "admin", ""}},
		{page: "delayed-submit", code: acrederr.SubmitBlocked, values: []string{username, "", "on"}},
		{page: "identifier-alert", filled: []string{"username"}},
		{page: "next-step", filled: both, post: login},
		{page: "identifier-hidden-required", filled: []string{"username"}},
		{page: "shadowed-names", filled: both, post: form("email", username, "pw", password,
			"getRootNode", "", "isConnected", "", "addEventListener", "", "elements", "")},
		{page: "alert-on-submit", code: acrederr.PageUnresponsive},
		{page: "alert-on-input", code: acrederr.PageUnresponsive, submitted: false},
		{page: "keeps-value", filled: both, values: []string{username, ""}},
		{page: "combined", filled: all, post: combined},
		{page: "combined", name: "replaced while waiting", replace: true,
			code: acrederr.NoField, values: []string{"", "", ""}},
		{page: "combined-mfa", filled: all, post: form("email", username, "pw", password, "mfa", code)},
		{page: "split", name: "signing in", filled: totpOnly, post: url.Values{"d": strings.Split(code, "")}},
		{page: "otp", name: "signing in", filled: totpOnly, post: form("zipcode", "", "otp", code)},
		{page: "signup", code: acrederr.NoField, values: []string{"", "", "", ""}},
		{page: "invite", filled: both, post: form("u", username, "pw", password, "invite_code", "")},
		{page: "company", filled: []string{"username"}, post: form("email", username, "company_code", "")},
		{page: "code-and-email", code: acrederr.AmbiguousField, values: []string{"", ""}},
		{page: "code-and-email", name: "named", only: totpOnly, filled: totpOnly, values: []string{code, ""}},
		{page: "confirm", only: []string{"password"}, filled: []string{"password"}, values: []string{password}},
		{page: "confirm", name: "submitted", only: []string{"password"}, submit: &yes,
			filled: []string{"password"}, post: form("pw", password)},
		{page: "plain-code-and-email", code: acrederr.AmbiguousField, values: []string{"", ""}},
		{page: "signin-and-promo", filled: both, post: login},
		{page: "login-code", code: acrederr.AmbiguousField, values: []string{""}},
		{page: "login-code", name: "named", only: totpOnly, submit: &yes, filled: totpOnly,
			post: form("login_code", code)},
		{page: "signup-shown", code: acrederr.NoField, values: []string{"", ""}},
		{page: "login-and-code", filled: both, post: login},
		{page: "marked-username", filled: both, post: form("mfa-username", username, "pw", password)},
		{page: "login", name: "no password value", alias: "no-password",
			code: acrederr.NoValue, values: []string{"", ""}},
		{page: "confirm", name: "listed username missing", only: []string{"username", "password"},
			code: acrederr.NoField, values: []string{""}},
		{page: "login-and-code", name: "submit across forms", only: []string{"password", "totp"}, submit: &yes,
			code: acrederr.NoSubmitControl, values: []string{"", "", ""}},
		{page: "register", only: joining, submit: &yes, filled: joining, post: joined},
		{page: "register", name: "signing in", code: acrederr.NoField, values: []string{"", "", ""}},
		{page: "register-unmarked", only: joining, submit: &yes, filled: joining, post: joined},
		{page: "register-single", only: joining, submit: &yes, filled: joining,
			post: form("email", username, "pw", password)},
		{page: "register-code", only: fresh, filled: fresh, values: []string{"", password, ""}},
		{page: "register-short", only: joining, submit: &yes, code: acrederr.NoField, values: []string{"", "", ""}},
		{page: "register-strips", only: joining, submit: &yes, code: acrederr.NoField,
			values: []string{username, "", ""}},
		{page: "register-unpasted", only: joining, submit: &yes, code: acrederr.NoField,
			values: []string{username, "", ""}},
		{page: "register-locked-again", only: fresh, code: acrederr.NoField, values: []string{"", "", ""}},
		{page: "change-locked", only: fresh, code: acrederr.NoField, values: []string{"", "", ""}},
		{page: "register-revealed", only: fresh, code: acrederr.NoField, values: []string{"", "", ""}},
		{page: "register-added", only: fresh, code: acrederr.NoField, values: []string{"", "", ""}},
		{page: "register-added-late", only: joining, submit: &yes, code: acrederr.AmbiguousField,
			values: []string{username, "", ""}},
		{page: "register-turns-shown", only: fresh, code: acrederr.NoField, values: []string{"", ""}},
		{page: "register-turns-current", only: fresh, code: acrederr.NoField, values: []string{"", "", "", ""}},
		{page: "confirmation-shown", only: fresh, code: acrederr.AmbiguousField, values: []string{"", "", ""}},
		{page: "confirmation-outside", only: fresh, code: acrederr.AmbiguousField, values: []string{"", "", ""}},
		{page: "register-beside-login", only: fresh, filled: fresh, values: []string{"", "", "", password}},
		{page: "formless-two", only: joining, code: acrederr.AmbiguousField, values: []string{"", "", "", ""}},
		{page: "register-fullname", only: joining, filled: joining, values: []string{username, "", password}},
		{page: "change-half-marked", only: fresh, filled: fresh, values: []string{"", password}},
		{page: "register-short-code", only: []string{"new-password", "totp"}, code: acrederr.NoField,
			values: []string{"", "", ""}},
		{page: "register-shown-code", only: []string{"new-password", "totp"}, code: acrederr.NoField,
			values: []string{"", "", ""}},
		{page: "replaced-shown", only: fresh, code: acrederr.NoField, values: []string{"", ""}},
		{page: "replaced-empty", only: fresh, code: acrederr.NoField, values: []string{"", ""}},
		{page: "replaced-one", only: fresh, code: acrederr.NoField, values: []string{"", "", ""}},
		{page: "self-submit-removed", only: fresh, submit: &yes, filled: fresh, post: form("email", "", "pw", password)},
		{page: "restored", only: fresh, code: acrederr.AmbiguousField, values: []string{"", password, ""}},
		{page: "restored-after-submit", only: fresh, submit: &yes, code: acrederr.NoField, values: []string{password}},
		{page: "code-kept-hidden", only: totpOnly, submit: &yes, filled: totpOnly, post: form("otp", code),
			values: []string{code}},
		{page: "register-removed", only: fresh, code: acrederr.NoField, values: []string{""}},
		{page: "signup-confirm", name: "registering", only: fresh, code: acrederr.AmbiguousField,
			values: []string{"", "", ""}},
		{page: "confirmation-marked", only: fresh, code: acrederr.AmbiguousField, values: []string{"", "", ""}},
		{page: "signup-shown", name: "registering", only: fresh, code: acrederr.NoField, values: []string{"", ""}},
		{page: "new-locked", only: fresh, code: acrederr.NoField, values: []string{"", ""}},
		{page: "change", only: fresh, code: acrederr.AmbiguousField, values: []string{"", "", ""}},
		{page: "change-marked", only: fresh, filled: fresh, values: []string{"", password, password}},
		{page: "login", name: "registering", only: joining, filled: joining, values: []string{username, password}},
		{page: "login-and-code", name: "registering", only: []string{"new-password", "totp"},
			filled: []string{"new-password", "totp"}, values: []string{"", password, code}},
		{page: "hidden-new-in-signin", code: acrederr.NoField, values: []string{"", "", ""}},
		{page: "hidden-new-in-signin", name: "registering", only: fresh, code: acrederr.NoField,
			values: []string{"", "", ""}},
		{page: "new-elsewhere", code: acrederr.NoField, values: []string{"", ""}},
		{page: "login", name: "listed field missing", only: []string{"password", "totp"},
			code: acrederr.NoField, values: []string{"", ""}},

		{page: "three-fields", alias: "aws", filled: []string{"username", "password", "account id"},
			post: form("acct", "123456789012", "username", username, "pw", password)},
		{page: "three-fields", name: "two names, one input", alias: "double", code: acrederr.AmbiguousField,
			values: []string{"", "", ""}},
		{page: "email-and-token", alias: "mailed", code: acrederr.NoField, values: []string{"", ""}},
		{page: "three-fields", name: "listed without it", alias: "aws", only: both, filled: both,
			values: []string{"", username, password}},
		{page: "key-settings", alias: "keys", code: acrederr.NoField, values: []string{"", ""}},
		{page: "key-readonly", alias: "keys", code: acrederr.NoField, values: []string{"w", ""}},
		{page: "number-and-code", alias: "worded", code: acrederr.NoField, values: []string{"", "", "", ""}},
		{page: "login", name: "unmatched named field", alias: "aws", filled: both, post: signin},
		{page: "account-step", alias: "field", filled: []string{"account"}, post: form("account", "123456789012")},
		{page: "account-twice", alias: "field", code: acrederr.AmbiguousField, values: []string{"", ""}},
		{page: "account-twice", name: "listed", alias: "field", only: []string{"account"},
			code: acrederr.AmbiguousField, values: []string{"", ""}},
		{page: "settings", name: "listed", alias: "keys", only: []string{"Company", "api KEY"},
			filled: []string{"company", "API key"}, values: []string{"", "Acme, Inc.", password}},
		{page: "settings", name: "signing in", alias: "keys", code: acrederr.NoField, values: []string{"", "", ""}},
		{page: "account-search", alias: "field", code: acrederr.NoField, values: []string{""}},
		{page: "account-role-search", alias: "field", code: acrederr.NoField, values: []string{""}},
		{page: "account-elsewhere", alias: "field", code: acrederr.NoValue, values: []string{"", "", ""}},
		{page: "account-elsewhere", name: "beside a sign-in", alias: "aws", filled: both, post: login},
		{page: "keeps-pin", alias: "pin", filled: []string{"username", "password", "pin"},
			values: []string{username, "", ""}},
		{page: "keeps-pin", name: "no submit", alias: "pin", submit: &no, code: acrederr.NoField,
			values: []string{"", "", ""}},
		{page: "keeps-pin", name: "listed", alias: "pin", only: []string{"pin"}, code: acrederr.NoField,
			values: []string{"", "", ""}},
		{page: "pin-step", alias: "pin", filled: []string{"pin"}, post: form("pin", "4321")},
		{page: "pin-step", name: "not secret", alias: "coded", only: []string{"pin"},
			code: acrederr.NoField, values: []string{""}},
		{page: "pin-current", alias: "pin", filled: []string{"password"}, post: form("pin", password)},
		{page: "pin-turns-text", alias: "pin", code: acrederr.NoField, values: []string{username, "", ""}},
		{page: "account-replaced", alias: "worded", code: acrederr.NoField, values: []string{username, "", ""}},
		{page: "account-dashed", alias: "aws", filled: []string{"username", "password", "account id"},
			post: form("email", username, "pw", password, "acct", "1234-5678-9012")},
		{page: "pin-emptied", alias: "pin", code: acrederr.NoField, values: []string{username, "", ""}},
		{page: "pin-cloned", alias: "pin", code: acrederr.NoField, values: []string{username, "", ""}},
		{page: "pin-cloned-shown", alias: "pin", code: acrederr.NoField, values: []string{username, "", ""}},
		{page: "pin-shown", alias: "pin", code: acrederr.NoField, values: []string{username, "", ""}},
		{page: "pin-step-cloned", alias: "pin", code: acrederr.NoField, values: []string{""}},
		{page: "register-pin", alias: "pin", only: []string{"new-password", "pin"}, submit: &yes,
			code: acrederr.NoField, values: []string{"", "", "", ""}},
		{page: "pin-number", alias: "words", code: acrederr.NoField, values: []string{""}},
		{page: "login", name: "named after the password input", alias: "plain-pw", filled: both, post: signin},
		{page: "code-word", alias: "coded", filled: totpOnly, post: form("code", code)},
		{page: "code-word", name: "no seed", alias: "uncoded", filled: []string{"code"}, post: form("code", "X1")},
		{page: "code-marked", alias: "coded", only: []string{"pin"}, code: acrederr.NoField, values: []string{""}},
		{page: "register-company", alias: "keys", only: []string{"company"}, filled: []string{"company"},
			values: []string{"", "Acme, Inc.", "", ""}},
		{page: "register-company", name: "signing in", alias: "keys", code: acrederr.NoField,
			values: []string{"", "", "", ""}},
	}
	for _, tc := range tests {
		t.Run(strings.TrimSpace(tc.page+" "+tc.name), func(t *testing.T) {
			mu.Lock()
			posts = nil
			mu.Unlock()
			id, page := browser.Open(t, server.URL+"/"+tc.page)
			// The queue reads the clock only after the fields are detected.
			clock := func() time.Time { return now }
			if tc.replace {
				replace := sync.OnceFunc(func() {
					if got := browser.Eval(t, id, `function () {
						const old = document.querySelector("[name=otp]");
						old.replaceWith(old.cloneNode());
						return true;
					}`); got != "true" {
						t.Errorf("the input was not replaced: %q", got)
					}
				})
				clock = func() time.Time { replace(); return now }
			}
			cache := t.TempDir()
			filler := &fill.Filler{
				Browser:     browser.Browser,
				Accounts:    accounts,
				Queue:       &totp.Queue{CacheDir: cache, Now: clock},
				CallTimeout: 3 * time.Second,
				SubmitWait:  time.Second,
				LookWait:    200 * time.Millisecond,
			}
			alias := cmp.Or(tc.alias, "site")
			// An explicit target: the tab of an open dialog may outlive its subtest.
			result, err := filler.Fill(t.Context(),
				fill.Options{Alias: alias, Only: tc.only, TargetID: page, Submit: tc.submit})
			if strings.HasPrefix(tc.page, "register-added") || tc.page == "register-revealed" ||
				tc.page == "register-removed" {
				retry := tc.page != "register-added-late" && tc.page != "register-removed"
				if err == nil || strings.Contains(err.Error(), "retry to fill them all") != retry {
					t.Errorf("error = %v, want a retry offered: %v", err, retry)
				}
				if retry {
					again, retried := filler.Fill(t.Context(), fill.Options{Alias: alias, Only: fresh, TargetID: page})
					if retried != nil {
						t.Fatalf("retry = %+v, %v", again, retried)
					}
					if got := browser.Eval(t, id, chrometest.Values); strings.Count(got, password) != 2 {
						t.Errorf("after the retry, values = %s", got)
					}
					tc.values = nil
				}
			}
			submit := len(tc.only) == 0
			if tc.submit != nil {
				submit = *tc.submit
			}
			// A code is reserved only for a fill that took one, or whose code
			// field was replaced during the wait.
			reserved, _ := os.ReadDir(cache)
			if want := tc.replace || slices.Contains(tc.filled, "totp"); (len(reserved) > 0) != want {
				t.Errorf("reserved = %v, want %v", len(reserved) > 0, want)
			}
			if tc.code != "" {
				e, ok := err.(*acrederr.Error)
				if !ok || e.Code != tc.code {
					t.Fatalf("error = %v, want %s", err, tc.code)
				}
				// A refusal does not claim to have cleared what the page put back.
				if back := slices.Contains(tc.values, password); back != strings.Contains(e.Message, "put the new password back") {
					t.Errorf("message = %q, password left = %v", e.Message, back)
				}
				// A label never carries what a text area holds.
				if details := fmt.Sprint(e.Details); strings.Contains(details, "whsec") {
					t.Errorf("details = %s", details)
				}
				if tc.code == acrederr.PageUnresponsive && e.Details["submitted"] != tc.submitted {
					t.Errorf("details = %v, want submitted %v", e.Details, tc.submitted)
				}
			} else if err != nil {
				t.Fatal(err)
			} else if !slices.Equal(result.Filled, tc.filled) || result.Submitted != submit {
				t.Errorf("result = %+v", result)
			}

			// The click happens after the call that schedules it returns.
			deadline := time.Now().Add(5 * time.Second)
			for tc.post != nil {
				mu.Lock()
				n := len(posts)
				mu.Unlock()
				if n > 0 || time.Now().After(deadline) {
					break
				}
				time.Sleep(20 * time.Millisecond)
			}
			mu.Lock()
			defer mu.Unlock()
			var want []url.Values
			if tc.post != nil {
				want = []url.Values{tc.post}
			}
			if len(posts) != len(want) || len(want) > 0 && posts[0].Encode() != want[0].Encode() {
				t.Errorf("posts = %v, want %v", posts, want)
			}
			if tc.values != nil {
				wantJSON, _ := json.Marshal(tc.values)
				if got := browser.Eval(t, id, chrometest.Values); got != string(wantJSON) {
					t.Errorf("values = %s, want %s", got, wantJSON)
				}
			}
		})
	}
}
