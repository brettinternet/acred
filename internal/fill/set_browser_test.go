//go:build browser

package fill_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/brettinternet/acred/internal/chrometest"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/vault"
)

const (
	cur = `autocomplete="current-password"`
	nw  = `autocomplete="new-password"`
	off = `autocomplete="off"`
)

func pw(attr string) string  { return `<input type="password" ` + attr + `>` }
func txt(attr string) string { return `<input ` + attr + `>` }
func l(text, in string) string {
	return `<label>` + text + ` ` + in + `</label><br>`
}
func f(parts ...string) string {
	return `<form action="/x">` + strings.Join(parts, "") + `<button>Go</button></form>`
}

// setForms are forms that set or change a password. want says what goes into
// each input, in order: the new password n, the old o, the username u, or
// nothing -. A form with nothing in any is refused or left alone.
var setForms = []struct{ name, sets, want, html string }{
	{"github-signup", "create", "- n u", f(l("Email", txt(`type="email" name="user[email]" autocomplete="email"`)), l("Password", pw(`name="user[password]" `+nw)), l("Username", txt(`name="user[login]" autocomplete="username"`)))},
	{"google-signup", "create", "n n -", f(l("Password", pw(`name="Passwd" `+nw)), l("Confirm", pw(`name="PasswdAgain" `+nw)), l("Show password", txt(`type="checkbox"`)))},
	{"microsoft-signup", "create", "n", f(l("Create password", pw(`name="Password" aria-label="Create a password" `+nw)))},
	{"apple-signup", "create", "- u n n -", f(l("First", txt(`name="firstName"`)), l("Email", txt(`type="email" autocomplete="username"`)), l("Password", pw(nw)), l("Confirm password", pw(nw)), l("Phone", txt(`type="tel"`)))},
	{"amazon-signup", "create", "- - n n", f(l("Your name", txt(`name="customerName"`)), l("Mobile number or email", txt(`type="email" name="email"`)), l("Password (at least 6)", pw(`name="password" id="ap_password" placeholder="At least 6 characters"`)), l("Re-enter password", pw(`name="passwordCheck" id="ap_password_check"`)))},
	{"django-signup", "create", "u n n", f(l("Username", txt(`name="username" autocomplete="username"`)), l("Password", pw(`name="password1" `+nw)), l("Password confirmation", pw(`name="password2" `+nw)))},
	{"django-old-unmarked", "create", "- n n", f(l("Username", txt(`name="username"`)), l("Password", pw(`name="password1"`)), l("Password confirmation", pw(`name="password2"`)))},
	{"devise-signup", "create", "- n n", f(l("Email", txt(`type="email" name="user[email]" autocomplete="email"`)), l("Password (6 characters minimum)", pw(`name="user[password]" `+nw)), l("Password confirmation", pw(`name="user[password_confirmation]" `+nw)))},
	{"laravel-register", "create", "- - n n", f(l("Name", txt(`name="name"`)), l("E-Mail Address", txt(`type="email" name="email"`)), l("Password", pw(`name="password" `+nw)), l("Confirm Password", pw(`name="password_confirmation" `+nw)))},
	{"keycloak-register", "create", "- n n", f(l("Username", txt(`name="username"`)), l("Password", pw(`id="password" name="password" `+nw)), l("Confirm password", pw(`id="password-confirm" name="password-confirm"`)))},
	{"auth0-signup", "create", "- n", f(l("Email address", txt(`type="text" name="email" autocomplete="email"`)), l("Password", pw(`name="password" `+nw)))},
	{"wordpress-reset-text", "create", "- -", f(l("New password", txt(`type="text" name="pass1" autocomplete="off"`)), l("Confirm new password", pw(`name="pass2" autocomplete="off"`)))},
	{"discourse-current-marked", "create", "- - -", f(l("Email", txt(`type="email"`)), l("Username", txt(`autocomplete="username"`)), l("Password", pw(cur)))},
	{"gitlab-signup", "create", "- n", f(l("Username", txt(`name="new_user[username]"`)), l("Password", pw(`name="new_user[password]" `+nw)))},
	{"show-toggle-text", "create", "- -", f(l("Password", txt(`type="text" `+nw)), l("Confirm", pw(nw)))},
	{"pin-between-signup", "create", "n - n", f(l("Password", pw(nw)), l("PIN", pw(`name="pin" inputmode="numeric" maxlength="4"`)), l("Confirm password", pw(nw)))},
	{"hint-between", "create", "- - -", f(l("Password", pw(`name="password"`)), l("Password hint", txt(`name="hint"`)), l("Confirm password", pw(`name="password_confirm"`)))},
	{"signin-beside-signup", "create", "- - u n", f(l("User", txt(`name="u" autocomplete="username"`)), l("Password", pw(cur))) + f(l("Email", txt(`type="email" autocomplete="username"`)), l("Password", pw(nw)))},
	{"signin-beside-signup-unmarked", "create", "- - - - -", f(l("User", txt(`name="u"`)), l("Password", pw(`name="p"`))) + f(l("Email", txt(`type="email" name="e"`)), l("Password", pw(`name="p1"`)), l("Confirm password", pw(`name="p2"`)))},
	{"no-form-signup", "create", "u n n", `<div>` + l("Email", txt(`type="email" autocomplete="username"`)) + l("Password", pw(nw)) + l("Repeat password", pw(nw)) + `</div>`},
	{"de-signup", "create", "- n n", f(l("E-Mail", txt(`type="email"`)), l("Passwort", pw(`name="passwort"`)), l("Passwort bestätigen", pw(`name="passwort_bestaetigen"`)))},
	{"de-signup-wdh", "create", "n n", f(l("Kennwort", pw(`name="kennwort"`)), l("Kennwort wiederholen", pw(`name="kennwort_wdh"`)))},
	{"fr-signup", "create", "n n", f(l("Mot de passe", pw(`name="motdepasse"`)), l("Confirmez le mot de passe", pw(`name="confirmation"`)))},
	{"es-signup", "create", "n n", f(l("Contraseña", pw(`name="clave"`)), l("Repetir contraseña", pw(`name="clave_repetida"`)))},
	{"single-unmarked-signup", "create", "- -", f(l("Email", txt(`type="email"`)), l("Choose a password", pw(`name="password"`)))},
	{"disabled-confirm", "create", "- -", f(l("Password", pw(nw)), l("Confirm", pw(nw+" disabled")))},
	{"readonly-until-focus", "create", "- -", f(l("Password", pw(nw+" readonly")), l("Confirm", pw(nw+" readonly")))},
	{"hidden-honeypot", "create", "- - -", f(pw(`style="display:none" name="fake"`), l("Password", pw(nw)), l("Confirm", pw(nw)))},
	{"offscreen-honeypot", "create", "- -", f(pw(`style="position:absolute;left:-9999px" name="fake"`), l("Password", pw(nw)))},
	{"invisible-signin-plus-hidden-signup", "create", "- - -", f(l("User", txt(`autocomplete="username"`)), l("Password", pw(cur))) + `<div style="display:none">` + f(l("Password", pw(nw))) + `</div>`},
	{"email-change-with-password", "create", "- -", f(l("New email", txt(`type="email"`)), l("Password", pw(cur)))},
	{"username-unmarked-signup", "create", "- n", f(l("Username", txt(`name="username"`)), l("Password", pw(nw)))},
	{"github-change", "change", "o n n", f(l("Old password", pw(`name="user[old_password]" `+cur)), l("New password", pw(`name="user[password]" `+nw)), l("Confirm new password", pw(`name="user[password_confirmation]" `+nw)))},
	{"google-change", "change", "n n", f(l("New password", pw(`name="password" `+nw)), l("Confirm new password", pw(`name="confirmation_password" `+nw)))},
	{"microsoft-change", "change", "o n n", f(l("Current password", pw(`name="iCurPassword"`)), l("New password", pw(`name="iPassword"`)), l("Reenter password", pw(`name="iRetypePassword"`)))},
	{"apple-change", "change", "o n n", f(l("Current Password", pw(cur)), l("New Password", pw(nw)), l("Confirm New Password", pw(nw)))},
	{"amazon-change", "change", "o n n", f(l("Current password", pw(`name="password"`)), l("New password", pw(`name="passwordNew"`)), l("Reenter new password", pw(`name="passwordNewCheck"`)))},
	{"django-change", "change", "o n n", f(l("Old password", pw(`name="old_password" `+cur)), l("New password", pw(`name="new_password1" `+nw)), l("New password confirmation", pw(`name="new_password2" `+nw)))},
	{"devise-edit", "change", "- n n o", f(l("Email", txt(`type="email" name="user[email]" autocomplete="email"`)), l("Password (leave blank)", pw(`name="user[password]" `+nw)), l("Password confirmation", pw(`name="user[password_confirmation]" `+nw)), l("Current password (we need it)", pw(`name="user[current_password]" `+cur)))},
	{"laravel-change-unmarked", "change", "o n n", f(l("Current Password", pw(`name="current_password"`)), l("New Password", pw(`name="password"`)), l("Confirm Password", pw(`name="password_confirmation"`)))},
	{"keycloak-update", "change", "- - n n", f(txt(`type="text" name="username" autocomplete="username" readonly style="display:none"`), pw(`name="password" `+cur+` style="display:none"`), l("New Password", pw(`name="password-new" `+nw)), l("Confirm password", pw(`name="password-confirm" `+nw)))},
	{"auth0-reset", "change", "n n", f(l("New password", pw(`name="password-reset" `+nw)), l("Re-enter new password", pw(`name="re-enter-password" `+nw)))},
	{"wordpress-profile", "change", "n n", f(l("New Password", pw(`name="pass1" `+nw)), l("Repeat New Password", pw(`name="pass2" `+nw)))},
	{"current-last-marked", "change", "n n o", f(l("New password", pw(nw)), l("Confirm", pw(nw)), l("Current password", pw(cur)))},
	{"gitlab-change", "change", "o n n", f(l("Current password", pw(`name="user[password]"`)), l("New password", pw(`name="user[new_password]" `+nw)), l("Password confirmation", pw(`name="user[password_confirmation]" `+nw)))},
	{"current-last-unmarked", "change", "- - -", f(l("New password", pw(`name="np"`)), l("Confirm new password", pw(`name="cp"`)), l("Password", pw(`name="pw"`)))},
	{"no-confirm", "change", "o n", f(l("Current password", pw(cur)), l("New password", pw(nw)))},
	{"no-confirm-unmarked", "change", "o n", f(l("Current password", pw(`name="current"`)), l("New password", pw(`name="new"`)))},
	{"current-marked-new", "change", "- - -", f(l("Password", pw(nw)), l("New password", pw(nw)), l("Confirm", pw(nw)))},
	{"current-marked-off", "change", "o n n", f(l("Current password", pw(off)), l("New password", pw(off)), l("Confirm new password", pw(off)))},
	{"current-off-new-marked", "change", "- - -", f(l("Password", pw(off)), l("New password", pw(nw)), l("Confirm password", pw(nw)))},
	{"pin-before-new", "change", "- - -", f(l("Transaction PIN", pw(`name="pin" inputmode="numeric" maxlength="6"`)), l("New password", pw(nw)), l("Confirm password", pw(nw)))},
	{"security-answer-before", "change", "- - -", f(l("Security answer", pw(`name="answer"`)), l("New password", pw(nw)), l("Confirm password", pw(nw)))},
	{"current-pin-new-confirm", "change", "- - - -", f(l("Current password", pw(cur)), l("PIN", pw(`name="pin"`)), l("New password", pw(nw)), l("Confirm", pw(nw)))},
	{"recovery-key-before", "change", "- - -", f(l("Recovery key", pw(`name="recoveryKey"`)), l("Create a password", pw(nw)), l("Confirm", pw(nw)))},
	{"signin-beside-change", "change", "- - o n n", f(l("Email", txt(`type="email"`)), l("Password", pw(cur))) + f(l("Current password", pw(cur)), l("New password", pw(nw)), l("Confirm", pw(nw)))},
	{"email-unmarked-beside-change", "change", "- - - - -", f(l("New email", txt(`type="email"`)), l("Password", pw(`name="p"`))) + f(l("Current password", pw(`name="current_password"`)), l("New password", pw(`name="new_password"`)), l("Confirm new password", pw(`name="confirm_password"`)))},
	{"no-form-change", "change", "o n n", `<div>` + l("Current password", pw(cur)) + l("New password", pw(nw)) + l("Confirm", pw(nw)) + `</div>`},
	{"de-change", "change", "o n n", f(l("Aktuelles Passwort", pw(`name="a"`)), l("Neues Passwort", pw(`name="b"`)), l("Neues Passwort wiederholen", pw(`name="c"`)))},
	{"de-change-marked", "change", "o n n", f(l("Aktuelles Passwort", pw(cur)), l("Neues Passwort", pw(nw)), l("Passwort bestätigen", pw(nw)))},
	{"de-current-last-half", "change", "n n o", f(l("Neues Passwort", pw(nw)), l("Passwort bestätigen", pw(nw)), l("Altes Passwort", pw(`name="x"`)))},
	{"fr-change", "change", "o n n", f(l("Mot de passe actuel", pw(`name="a"`)), l("Nouveau mot de passe", pw(`name="b"`)), l("Confirmer le mot de passe", pw(`name="c"`)))},
	{"es-change", "change", "o n n", f(l("Contraseña actual", pw(`name="a"`)), l("Nueva contraseña", pw(`name="b"`)), l("Confirmar contraseña", pw(`name="c"`)))},
	{"fr-current-marked-new-2", "change", "- -", f(l("Mot de passe actuel", pw(nw)), l("Nouveau mot de passe", pw(nw)))},
	{"de-current-marked-new-2", "change", "- -", f(l("Altes Passwort", pw(nw)), l("Neues Passwort", pw(nw)))},
	{"es-old-marked-new-2", "change", "- -", f(l("Contraseña anterior", pw(nw)), l("Nueva contraseña", pw(nw)))},
	{"your-current-marked-new", "change", "- -", f(l("Your current password", pw(nw)), l("New password", pw(nw)))},
	{"enter-old-marked-new", "change", "- -", f(l("Enter your old password", pw(nw)), l("New password", pw(nw)))},
	{"oldpassword-run-marked-new", "change", "- -", f(l("Password", pw(nw+` name="oldpassword"`)), l("New password", pw(nw+` name="newpassword"`)))},
	// A confirmation that shows what is typed.
	{"de-shown-confirm", "change", "- - -", f(l("Aktuelles Passwort", pw(cur)), l("Neues Passwort", pw(nw)), l("Passwort bestätigen", txt(`type="text"`)))},
	{"fr-shown-confirm", "create", "- -", f(l("Mot de passe", pw(nw)), l("Confirmer le mot de passe", txt(`type="text"`)))},
	{"es-shown-email-confirm", "create", "n -", f(l("Contraseña", pw(nw)), l("Confirmar correo", txt(`type="text"`)))},
	{"readonly-new", "change", "- - -", f(l("Current password", pw(cur)), l("New password", pw(nw+" readonly")), l("Confirm", pw(nw+" readonly")))},
	{"disabled-current", "change", "- - -", f(l("Current password", pw(cur+" disabled")), l("New password", pw(nw)), l("Confirm", pw(nw)))},
	{"disabled-unmarked-current", "change", "- - -", f(l("Current password", pw("disabled")), l("New password", pw(nw)), l("Confirm", pw(nw)))},
	{"readonly-unmarked-current", "change", "- - -", f(l("Current password", pw("readonly name=current_password")), l("New password", pw(nw)), l("Confirm", pw(nw)))},
	{"hidden-current", "change", "- n n", f(`<div style="display:none">`+l("Current password", pw(cur))+`</div>`, l("New password", pw(nw)), l("Confirm", pw(nw)))},
	{"show-current-text", "change", "- - -", f(l("Current password", txt(`type="text" `+cur)), l("New password", pw(nw)), l("Confirm", pw(nw)))},
	{"show-current-text-unmarked", "change", "- n n", f(l("Current password", txt(`type="text" name="current_password"`)), l("New password", pw(nw)), l("Confirm", pw(nw)))},
	{"show-new-text", "change", "- - -", f(l("Current password", pw(cur)), l("New password", txt(`type="text" `+nw)), l("Confirm", pw(nw)))},
	{"three-unmarked", "change", "- - -", f(l("Password", pw(`name="a"`)), l("Password", pw(`name="b"`)), l("Password", pw(`name="c"`)))},
	{"current-marked-as-new", "change", "- - -", f(l("Current password", pw(`name="current" `+nw)), l("New password", pw(nw)), l("Confirm password", pw(nw)))},
	{"current-read-only", "change", "- - -", f(l("Current password", pw(cur+" readonly")), l("New password", pw(nw)), l("Confirm password", pw(nw)))},
	{"said-to-differ", "change", "- - -", f(l("Password", pw(cur)), l("New password, unlike your current one", pw(nw)), l("Confirm new password", pw(nw)))},
	{"unmarked-current-by-words-last", "change", "n n o", f(l("New password", pw(nw)), l("Confirm new password", pw(nw)), l("Contraseña anterior", pw(`name="x"`)))},
	{"unconfirmed-pair", "change", "- -", f(l("Password", pw(nw)), l("New password", pw(nw)))},
	{"unconfirmed-pair-signup", "create", "n n", f(l("Passwort", pw(nw)), l("Noch einmal", pw(nw)))},
	{"pin-current", "change", "- - -", f(l(`Current PIN`, pw(`name="pin"`)), l("New password", pw(nw)), l("Confirm", pw(nw)))},
	{"pin-current-marked-numeric", "change", "- - -", f(l(`Current PIN`, pw(`name="pin" inputmode="numeric"`)), l("New password", pw(nw)), l("Confirm", pw(nw)))},
	{"answer-existing", "change", "- - -", f(l(`Your existing security answer`, pw(`name="answer"`)), l("New password", pw(nw)), l("Confirm", pw(nw)))},
	{"recovery-previous", "change", "- - -", f(l(`Recovery key (from your previous device)`, pw(`name="recovery"`)), l("New password", pw(nw)), l("Confirm", pw(nw)))},
	{"account-existing", "change", "- - -", f(l(`Existing account number`, pw(`name="account"`)), l("New password", pw(nw)), l("Confirm", pw(nw)))},
	{"account-old-name", "change", "- - -", f(l(`Account number`, pw(`name="old_account_number"`)), l("New password", pw(nw)), l("Confirm", pw(nw)))},
	{"pin-placeholder-current", "change", "- - -", f(pw(`name="pin" placeholder="Enter current PIN"`), l("New password", pw(nw)), l("Confirm", pw(nw)))},
	{"answer-alt", "change", "- - -", f(l(`Security answer`, pw(`name="answer" id="answer-alt"`)), l("New password", pw(nw)), l("Confirm", pw(nw)))},
	{"answer-actualizar", "change", "- - -", f(l(`Respuesta de seguridad para actualizar`, pw(`name="respuesta"`)), l("New password", pw(nw)), l("Confirm", pw(nw)))},
	{"pin-labelledby-heading", "change", "- - -", `<form><h2 id=h>Change your current password</h2><input type=password name=pin aria-label="PIN" aria-labelledby=h><input type=password autocomplete=new-password><input type=password autocomplete=new-password></form>`},
	{"gold-pass", "change", "- - -", f(l(`Membership code`, pw(`name="goldpass"`)), l("New password", pw(nw)), l("Confirm", pw(nw)))},
	{"pt-2-hint-repeat", "change", "- -", f(l(`Senha atual`, pw(nw+` `)), l(`Nova senha. Do not repeat a password`, pw(nw+` `)))},
	{"pt-2-name2", "change", "- -", f(l(`Senha atual`, pw(nw+` `)), l(`Nova senha`, pw(nw+` name="password2"`)))},
	{"framework-pin-id", "change", "- - -", f(l(`PIN`, pw(`id="ember-old-12" name="pin"`)), l("New password", pw(nw)), l("Confirm", pw(nw)))},
	{"phrase-starred", "change", "o n n", f(l("Enter your old password *", pw(``)), l("New password", pw(nw)), l("Confirm", pw(nw)))},
	{"phrase-camel-name", "change", "o n n", f(pw(`name="currentPassword"`), l("New password", pw(nw)), l("Confirm", pw(nw)))},
	{"phrase-form-name", "change", "o n n", f(pw(`name="user[current_password]"`), l("New password", pw(nw)), l("Confirm", pw(nw)))},
	{"phrase-prefixed-id", "change", "o n n", f(pw(`id="ember-12-old-password"`), l("New password", pw(nw)), l("Confirm", pw(nw)))},
	{"phrase-german", "change", "o n n", f(l("Aktuelles Passwort (required)", pw(``)), l("New password", pw(nw)), l("Confirm", pw(nw)))},
	{"phrase-french", "change", "o n n", f(l("Mot de passe actuel", pw(``)), l("New password", pw(nw)), l("Confirm", pw(nw)))},
	{"confirmed-pair", "change", "n n", f(l("Password", pw(nw+` name="password"`)), l("Confirm password", pw(nw+` name="password_confirmation"`)))},
	{"microsoft-current-last", "change", "n n o", f(l(`New password`, pw(`name="iPassword"`)), l(`Reenter password`, pw(`name="iRetypePassword"`)), l(`Current password`, pw(`name="iCurPassword"`)))},
	{"amazon-current-last", "change", "n n o", f(l(`New password`, pw(`id="ap_password_new"`)), l(`Reenter new password`, pw(`id="ap_password_new_check"`)), l(`Current password`, pw(`id="ap_password"`)))},
	{"laravel-current-last", "change", "n n o", f(l(`New Password`, pw(`name="password"`)), l(`Confirm Password`, pw(`name="password_confirmation"`)), l(`Current Password`, pw(`name="current_password"`)))},
	{"confirm-first", "change", "n o n", f(l(`Confirm new password`, pw(``)), l(`Current password`, pw(``)), l(`New password`, pw(``)))},
	{"no-confirm-current-last", "change", "n o", f(l(`New password`, pw(``)), l(`Current password`, pw(``)))},
	{"de-formal", "change", "o n n", f(l(`Ihr aktuelles Passwort`, pw(``)), l(`Neues Passwort`, pw(``)), l(`Neues Passwort bestätigen`, pw(``)))},
	{"fr-formal", "change", "o n n", f(l(`Votre mot de passe actuel`, pw(``)), l(`Nouveau mot de passe`, pw(``)), l(`Confirmez le mot de passe`, pw(``)))},
	{"es-formal", "change", "o n n", f(l(`Su contraseña actual`, pw(``)), l(`Su nueva contraseña`, pw(``)), l(`Repetir contraseña`, pw(``)))},
	{"current-dots", "change", "o n n", f(l(`Current password`, pw(`placeholder="••••••••"`)), l(`New password`, pw(``)), l(`Confirm new password`, pw(``)))},
	{"current-show-button", "change", "o n n", f(`<label>Current password <input type="password"> <button type="button">Show</button></label>`, l(`New password`, pw(``)), l(`Confirm new password`, pw(``)))},
	{"current-icon-title", "change", "o n n", f(l(`<svg width="8" height="8"><title>lock</title></svg> Current password`, pw(``)), l(`New password`, pw(``)), l(`Confirm new password`, pw(``)))},
	{"current-title-same", "change", "o n n", f(l(`Current password`, pw(`title="Your current password"`)), l(`New password`, pw(``)), l(`Confirm new password`, pw(``)))},
	{"name-only", "change", "o n n", f(pw(`name="mot_de_passe_actuel"`), l(`New password`, pw(``)), l(`Confirm new password`, pw(``)))},
	{"hinted-signup", "create", "n n", f(l(`Password (at least 6)`, pw(`placeholder="At least 6 characters"`)), l(`Re-enter password`, pw(``)))},
	{"title-disagrees", "change", "- - -", f(l(`Current password`, pw(`title="Security answer"`)), l(`New password`, pw(``)), l(`Confirm new password`, pw(``)))},
	{"title-new", "change", "- - -", f(l(`Current password`, pw(`title="New password"`)), l(`New password`, pw(``)), l(`Confirm new password`, pw(``)))},
	{"name-disagrees", "change", "- - -", f(l(`Current password`, pw(`name="pin"`)), l(`New password`, pw(``)), l(`Confirm new password`, pw(``)))},
	{"name-new", "change", "- - -", f(l(`Current password`, pw(`name="new_password"`)), l(`New password`, pw(``)), l(`Confirm new password`, pw(``)))},
	{"aria-disagrees", "change", "- - -", f(l(`Current password`, pw(`aria-label="PIN"`)), l(`New password`, pw(``)), l(`Confirm new password`, pw(``)))},
	{"id-disagrees", "change", "- - -", f(l(`Current password`, pw(`id="pin-1-old-password"`)), l(`New password`, pw(``)), l(`Confirm new password`, pw(``)))},
	{"current-name-alone", "change", "- - -", f(pw(`name="current"`), l(`New password`, pw(``)), l(`Confirm new password`, pw(``)))},
	{"current-of-an-account", "change", "- - -", f(l(`Current account`, pw(`name="password"`)), l(`New password`, pw(``)), l(`Confirm new password`, pw(``)))},
	{"current-button-only", "change", "- - -", f(`<label>PIN <input type="password"> <button type="button">current password</button></label>`, l(`New password`, pw(``)), l(`Confirm new password`, pw(``)))},
	{"two-currents", "change", "- - - -", f(l(`Current password`, pw(``)), l(`Old password`, pw(``)), l(`New password`, pw(``)), l(`Confirm new password`, pw(``)))},
	{"two-new", "change", "- - -", f(l(`Current password`, pw(``)), l(`New password`, pw(``)), l(`New password`, pw(``)))},
	{"two-confirmations", "change", "- - -", f(l(`Current password`, pw(``)), l(`Confirm password`, pw(``)), l(`Confirm new password`, pw(``)))},
	{"plain-beside-current", "change", "- - -", f(l(`Current password`, pw(``)), l(`Password`, pw(``)), l(`Confirm password`, pw(``)))},
	{"new-beside-verify", "change", "- -", f(l(`New password`, pw(nw)), l(`Verify your identity`, pw(nw)))},
	{"confirm-first-no-current", "change", "- -", f(l(`Confirm your password`, pw(``)), l(`New password`, pw(``)))},
	{"password2-says-new", "change", "- -", f(l(`Password`, pw(nw+` name="password1"`)), l(`New password`, pw(nw+` name="password2"`)))},
	{"mixed-marks-unclear", "change", "- - -", f(l(`Current password`, pw(``)), l(`New password`, pw(nw)), l(`Confirm with your transaction password`, pw(``)))},
	{"aria-hidden-label", "change", "- - -", f(l(`Current password`, pw(``)), l(`New password`, pw(``)), `<label for=q aria-hidden="true">Transaction PIN</label><input id=q type=password name=verification>`)},
	{"framework-names", "create", "n n", f(l(`Password`, pw(`id="mat-input-1"`)), l(`Confirm password`, pw(`id=":r2:-form-item"`)))},
	{"wordy-change", "change", "o n n", f(l(`Current password`, pw(``)), l(`Enter a new password (6 characters minimum)`, pw(``)), l(`Confirmation du mot de passe (erforderlich)`, pw(`name="re_password"`)))},
	{"password2-signup", "create", "n n", f(l(`Password`, pw(`name="password1"`)), l(`Password`, pw(`name="password2"`)))},
	{"name-of-another-password", "change", "- - -", f(l(`Current password`, pw(`name="apiPassword"`)), l(`New password`, pw(``)), l(`Confirm new password`, pw(``)))},
	{"alta", "change", "- - -", f(l(`Contraseña de alta`, pw(``)), l(`New password`, pw(``)), l(`Confirm new password`, pw(``)))},
	{"icon-class-around", "change", "- - -", f(`<div class="uses-material-icons">`, l(`PIN`, pw(`name="current_password"`)), `</div>`, l(`New password`, pw(``)), l(`Confirm new password`, pw(``)))},
	{"verification-slot", "change", "- - -", f(l(`Current password`, pw(``)), l(`New password`, pw(``)), l(`Verification`, pw(``)))},
	{"bracket-of-another", "change", "- - -", f(l(`Current password`, pw(``)), l(`New password`, pw(`name="smtp[password]"`)), l(`Confirm new password`, pw(``)))},
	{"framework-prefixes", "change", "o n n", f(l(`Current password`, pw(`name="ctl00$MainContent$CurrentPassword"`)), l(`New password (min. 8 characters)`, pw(`id="update_password_password"`)), l(`Confirm password`, pw(`placeholder="8+ characters" name="user[password_confirmation]"`)))},
	{"marked-pair-unknown-words", "change", "n n", f(l(`Nova senha`, pw(nw)), l(`Confirmar nova senha`, pw(nw)))},
	{"marked-pair-pick", "change", "n n", f(l(`Pick a password`, pw(nw)), l(`Confirm pick a password`, pw(nw)))},
	{"marked-current-says-new", "change", "- - -", f(l(`New password`, pw(cur)), l(`New password`, pw(nw)), l(`Confirm password`, pw(nw)))},
	{"marked-current-confirm", "change", "n n o", f(l(`New password`, pw(nw)), l(`Repeat new password`, pw(nw)), l(`Confirm your password`, pw(cur)))},
	{"hostile-name", "create", "- -", f(l(`Password`, pw(`name="`+strings.Repeat("dela", 40)+`x"`)), l(`Confirm password`, pw(``)))},
	{"framework-id-current", "change", "o n n", f(l(`Current password`, pw(`id="react-aria-12"`)), l(`New password`, pw(nw)), l(`Confirm new password`, pw(nw)))},
	{"new-main-password", "change", "- - -", f(l(`Current password`, pw(``)), l(`New password`, pw(`name="new_main_password"`)), l(`Confirm new password`, pw(``)))},
	{"current-su-password", "change", "- - -", f(l(`Current SU password`, pw(``)), l(`New password`, pw(``)), l(`Confirm new password`, pw(``)))},
	{"spaced-label", "change", "o n n", f(l(`Current password`+strings.Repeat(" ", 300), pw(``)), l(`New password`, pw(``)), l(`Confirm new password`, pw(``)))},
	{"title-hints", "change", "o n n", f(l(`Current password`, pw(cur+` title="Needed to set a new password"`)), l(`New password`, pw(nw+` title="Must differ from your current password"`)), l(`Confirm new password`, pw(nw)))},
	{"empty-brackets", "change", "o n n", f(l(`Password`, pw(`name="current_password[]"`)), l(`New password`, pw(nw)), l(`Confirm new password`, pw(nw)))},
	{"create-named-current", "change", "- - -", f(l(`Create password`, pw(`name="current_password"`)), l(`New password`, pw(nw)), l(`Confirm new password`, pw(nw)))},
	{"title-says-new", "change", "- - -", f(l(`Current password`, pw(cur+` title="New password"`)), l(`New password`, pw(nw)), l(`Confirm new password`, pw(nw)))},
}

// TestSetPassword fills each form, and fails where a password would go into an
// input that is not clearly its own.
func TestSetPassword(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<!doctype html><meta charset=utf-8>"))
	}))
	t.Cleanup(server.Close)
	browser := chrometest.Transports[0].Start(t)
	id, page := browser.Open(t, server.URL)
	const old = "old-Password-1"
	for _, form := range setForms {
		t.Run(form.name, func(t *testing.T) {
			accounts := &vault.Service{Store: &vault.MemoryStore{}}
			account := vault.Account{
				Alias: "site", Origins: []string{server.URL}, Username: "ann", Password: old,
				CreatedVia: vault.CreatedViaCLI,
			}
			var summary vault.AccountSummary
			var err error
			change := form.sets == "change"
			if change {
				if err = accounts.Save(t.Context(), account, false); err == nil {
					summary, err = accounts.Lookup(t.Context(), account.Alias)
				}
			} else {
				summary, err = vault.Unsaved(account.Alias, account.Origins, nil, []string{"username", "password"})
			}
			if err != nil {
				t.Fatal(err)
			}
			browser.Eval(t, id, fmt.Sprintf(`function () { document.body.innerHTML = %q }`, form.html))
			made := ""
			filler := &fill.Filler{Browser: browser.Browser, Accounts: accounts}
			_, err = filler.SetPassword(t.Context(), fill.NewPassword{
				TargetID: page, Account: summary, Change: change,
				Ready: func(ctx context.Context, checked fill.Checked) (vault.AccountSummary, error) {
					var err error
					if made, err = vault.GeneratePassword(checked.Length); err != nil {
						return vault.AccountSummary{}, err
					}
					account.Password = made
					if err := accounts.Save(ctx, account, change); err != nil {
						return vault.AccountSummary{}, err
					}
					return accounts.Lookup(ctx, account.Alias)
				},
			})
			var values []string
			raw := browser.Eval(t, id, `function () {
				return [...document.querySelectorAll("input")].map((el) => el.type === "checkbox" ? "" : el.value);
			}`)
			if err := json.Unmarshal([]byte(raw), &values); err != nil {
				t.Fatal(err)
			}
			got := make([]string, len(values))
			for i, v := range values {
				got[i] = map[string]string{old: "o", made: "n", "ann": "u"}[v]
				if v == "" {
					got[i] = "-"
				}
			}
			if strings.Join(got, " ") != form.want {
				t.Errorf("inputs hold %q, want %q (error %v)", strings.Join(got, " "), form.want, err)
			}
			// A form that is refused is refused before anything is saved.
			if err != nil && made != "" {
				t.Errorf("refused after the save: %v", err)
			}
		})
	}
}
