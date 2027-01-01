//go:build browser

// The extension reading the TOTP QR code that a page shows.
package e2e_test

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/brettinternet/acred/internal/chrometest"
)

// totpQR is a QR code of the test application's TOTP secret.
//
//go:embed testdata/totp-qr.svg
var totpQR string

var totpURI = fmt.Sprintf("otpauth://totp/test?secret=%s&period=%d", seed, period/time.Second)

// readerStandIn takes the place of BarcodeDetector, which not every browser has:
// a block of one of its colors is a code, which is read only from a picture that
// shows it.
const readerStandIn = `globalThis.BarcodeDetector = class {
	static async getSupportedFormats() { return ["qr_code"]; }
	async detect(picture) {
		const canvas = new OffscreenCanvas(picture.width, picture.height);
		const context = canvas.getContext("2d");
		context.drawImage(picture, 0, 0);
		const { data } = context.getImageData(0, 0, canvas.width, canvas.height);
		return Object.entries(CODES).flatMap(([color, rawValue]) => {
			const want = [0, 2, 4].map((at) => parseInt(color.slice(at, at + 2), 16));
			let found = 0;
			for (let i = 0; i < data.length; i += 4)
				if (want.every((value, j) => Math.abs(data[i + j] - value) < 60)) found++;
			return found > 1000 ? [{ rawValue }] : [];
		});
	}
};`

// newScanner is newEditor whose popup runs first before its own script, as
// popup.html is then built.
func newScanner(t *testing.T, first string) person {
	t.Helper()
	return newPersonWith(t, func() chrometest.Extension {
		return chrometest.StartAlteredExtension(t, func(dir string) {
			page := filepath.Join(dir, "popup.html")
			html, err := os.ReadFile(page)
			if err != nil {
				t.Fatal(err)
			}
			const own = `<script src="popup.js">`
			altered := strings.Replace(string(html), own, `<script src="first.js"></script>`+own, 1)
			if altered == string(html) {
				t.Fatal("popup.html has no " + own)
			}
			for name, content := range map[string]string{"popup.html": altered, "first.js": first} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
		})
	})
}

// paint shows a block of each color in the tab, and nothing else.
func (p person) paint(t *testing.T, tab string, colors ...string) {
	t.Helper()
	list, err := json.Marshal(append([]string{}, colors...))
	if err != nil {
		t.Fatal(err)
	}
	painted := p.x.Eval(t, tab, fmt.Sprintf(`async function () {
		document.body.replaceChildren(...%s.map((color) => {
			const block = document.createElement("div");
			Object.assign(block.style, { display: "inline-block", width: "100px", height: "100px",
				background: "#" + color });
			return block;
		}));
		await new Promise((drawn) => requestAnimationFrame(() => requestAnimationFrame(drawn)));
		return document.body.childElementCount;
	}`, list))
	if painted != fmt.Sprint(len(colors)) {
		t.Fatalf("painted %q of %v", painted, colors)
	}
}

// scan presses "Scan". The browser takes two pictures a second and no more.
func (f form) scan(t *testing.T) {
	t.Helper()
	time.Sleep(600 * time.Millisecond)
	f.focus(t, "#scan")
	f.press(t, f.page, "Enter")
}

// inputs returns what every input and choice of the form holds, but the TOTP
// secret, then that, its type, and what has the focus.
func (f form) inputs(t *testing.T) (others, totp, kind, focus string) {
	t.Helper()
	var got []string
	raw := f.x.Eval(t, f.page, `function () {
		const form = document.getElementById("save");
		const { totp } = form.elements;
		const others = [...form.querySelectorAll("input, select")].filter((each) => each !== totp);
		return [others.map((each) => each.value).join("|"), totp.value, totp.type, document.activeElement.id];
	}`)
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(raw, err)
	}
	return got[0], got[1], got[2], got[3]
}

// withoutTOTP takes the TOTP secret out of the person's account, and has the
// host save with no question.
func (p person) withoutTOTP(t *testing.T) {
	t.Helper()
	saving(t, "allow")
	account := *p.stored(t, alias)
	account.TOTP = nil
	if err := p.store.Delete(t.Context(), alias); err != nil {
		t.Fatal(err)
	}
	p.save(t, account)
}

// signsIn saves the scanned secret and signs in with codes from it.
func (f form) signsIn(t *testing.T, tab string) {
	t.Helper()
	f.press(t, f.page, "Enter") // the focus is on "Save"
	eventually(t, "the TOTP secret saved", func() bool {
		got := f.stored(t, alias)
		return got != nil && got.TOTP != nil
	})
	f.x.ClosePopup(t)
	for _, step := range []struct{ at, next string }{{"/login", "/totp"}, {"/totp", "/home"}} {
		f.goTo(t, tab, f.approved+step.at)
		f.x.Click(t, f.approved+step.at)
		f.choose(t, alias)
		f.closes(t)
		f.at(t, tab, f.approved+step.next)
	}
	if got := accepted(f.app, "/totp"); len(got) != 1 {
		t.Fatalf("accepted codes = %v", got)
	}
}

func TestPersonScansTOTP(t *testing.T) {
	const (
		same, again, other = "ff0000", "00ff00", "0000ff"
		web, hostile       = "ff00ff", "ffff00"
		refused            = "ff8000"
		broken             = "00ffff"
	)
	otherURI := "otpauth://totp/other?secret=GEZDGNBVGY3TQOJQ" // gitleaks:allow (test fixture)
	// A name of markup and direction marks, another site's issuer, and 10 kB, of
	// which the host keeps the secret alone.
	hostileURI := "otpauth://totp/<img src=x>\u202e" + strings.Repeat("a", 10000) +
		"?secret=" + seed + "&issuer=https://example.com"
	codes, err := json.Marshal(map[string]string{
		same: totpURI, again: totpURI, other: otherURI, web: "https://example.com/",
		hostile: hostileURI, refused: totpURI + "&digits=9", broken: "otpauth://totp/test?secret=" + seed + "\n&digits=8",
	})
	if err != nil {
		t.Fatal(err)
	}
	p := newScanner(t, "const CODES = "+string(codes)+";\n"+readerStandIn)
	p.withoutTOTP(t)
	login := p.approved + "/login"
	tab := p.x.OpenTab(t, login)
	p.x.Click(t, login)
	f := p.change(t, alias)
	before, _, _, _ := f.inputs(t)
	unchanged := func(totp string) {
		t.Helper()
		others, got, kind, _ := f.inputs(t)
		if others != before || got != totp || kind != "password" {
			t.Fatalf("others = %q (were %q), totp = %.80q as %s", others, before, got, kind)
		}
	}

	for _, page := range []struct {
		colors []string
		says   string
	}{
		{nil, "No QR code in view."},
		{[]string{web}, "No QR code in view."},
		{[]string{same, other}, "More than one QR code in view."},
	} {
		p.paint(t, tab, page.colors...)
		f.scan(t)
		p.says(t, page.says)
		unchanged("")
		if _, _, _, focus := f.inputs(t); focus != "scan" {
			t.Fatalf("focus on %q after %s", focus, page.says)
		}
	}
	// A code that is scrolled out of view is not in the picture.
	p.paint(t, tab, same)
	p.x.Eval(t, tab, `function () {
		document.body.style.paddingTop = "3000px";
		scrollTo(0, 0);
	}`)
	f.scan(t)
	p.says(t, "No QR code in view.")
	p.x.Eval(t, tab, `function () { document.body.style.paddingTop = "" }`)

	// A line break is refused, as in a paste.
	p.paint(t, tab, broken)
	f.scan(t)
	p.says(t, "A field value is 1 to 512 bytes, or 4096 for a secret one, with no control characters.")
	unchanged("")

	filled := func(uri string) {
		t.Helper()
		eventually(t, "the scanned secret", func() bool {
			_, got, _, focus := f.inputs(t)
			return got == uri && focus == "submit"
		})
		unchanged(uri)
		f.unkept(t, uri, seed)
	}
	// Hostile text goes into the input, and is nowhere else.
	p.paint(t, tab, hostile)
	f.scan(t)
	filled(hostileURI)
	shown := p.shows(t, "TOTP secret")
	if strings.Contains(shown, seed) || strings.Contains(shown, "aaaa") {
		t.Fatalf("the form shows what was read: %.200s", shown)
	}

	// What the host refuses goes in too, and its refusal repeats none of it.
	p.paint(t, tab, refused)
	f.scan(t)
	filled(totpURI + "&digits=9")
	f.press(t, f.page, "Enter")
	p.says(t, "A TOTP code has 6, 7, or 8 digits.")
	if p.stored(t, alias).TOTP != nil {
		t.Fatal("a refused URI was saved")
	}

	// The same code twice is one, and another QR code beside it is ignored.
	p.paint(t, tab, same, again, web)
	f.scan(t)
	filled(totpURI)
	// Leaving the form drops it.
	p.x.Eval(t, f.page, `function () { document.getElementById("back").click() }`)
	f.emptied(t, totpURI, seed)

	f = p.change(t, alias)
	f.scan(t)
	filled(totpURI)
	f.signsIn(t, tab)
	f.unkept(t, totpURI, seed)
}

// The window that "Open in window" opens pictures the active tab of the window
// that the popup was on, and only where the click on that tab allows it.
func TestPersonScansInAWindow(t *testing.T) {
	codes, err := json.Marshal(map[string]string{"ff0000": totpURI})
	if err != nil {
		t.Fatal(err)
	}
	p := newScanner(t, "const CODES = "+string(codes)+";\n"+readerStandIn)
	p.withoutTOTP(t)
	login := p.approved + "/login"
	tab := p.x.OpenTab(t, login)
	p.x.Click(t, login)
	popup := p.change(t, alias).page
	p.x.Eval(t, popup, `function () { document.getElementById("window").click() }`)
	eventually(t, "the window", func() bool { return p.x.Popup(t) != popup })
	f := form{p, p.x.Popup(t)}
	p.paint(t, tab, "ff0000")

	// Another tab, which the person gave no access to, is the active one.
	another := p.x.OpenTab(t, p.approved+"/totp")
	f.scan(t)
	p.says(t, "acred cannot see the page; open acred on it again.")
	if _, got, _, _ := f.inputs(t); got != "" {
		t.Fatalf("totp = %q", got)
	}
	p.x.Command(t, another, "Page.close", nil)

	f.scan(t)
	eventually(t, "the scanned secret", func() bool {
		_, got, kind, focus := f.inputs(t)
		return got == totpURI && kind == "password" && focus == "submit"
	})

	// The click allowed the site it was on, and not where the tab goes after.
	p.goTo(t, tab, p.unapproved+"/")
	f.scan(t)
	p.says(t, "acred cannot see the page; open acred on it again.")
	if _, got, _, _ := f.inputs(t); got != totpURI {
		t.Fatalf("totp = %q", got)
	}
	f.focus(t, "#submit")
	f.signsIn(t, tab)
}

func TestScanIsLeftOut(t *testing.T) {
	for name, first := range map[string]string{
		"no BarcodeDetector": `delete globalThis.BarcodeDetector;`,
		"no qr_code":         `globalThis.BarcodeDetector = class { static async getSupportedFormats() { return ["ean_13"] } };`,
	} {
		t.Run(name, func(t *testing.T) {
			p := newScanner(t, first)
			login := p.approved + "/login"
			p.x.OpenTab(t, login)
			p.x.Click(t, login)
			f := p.change(t, alias)
			time.Sleep(500 * time.Millisecond) // well after the browser has answered
			if got := p.x.Eval(t, f.page, `function () { return document.getElementById("scan").checkVisibility() }`); got != "false" {
				t.Fatalf("Scan is shown: %s", got)
			}
		})
	}
}

// With the browser's own reader, where it has one.
func TestPersonScansAQRCode(t *testing.T) {
	p := newPerson(t)
	p.withoutTOTP(t)
	login := p.approved + "/login"
	tab := p.x.OpenTab(t, login)
	p.x.Click(t, login)
	popup := p.x.Popup(t)
	eventually(t, "the popup", func() bool {
		return p.x.Eval(t, popup, `function () { return document.readyState }`) == `"complete"`
	})
	if p.x.EvalMain(t, popup, `"BarcodeDetector" in self`) != "true" {
		t.Skip("this browser has no BarcodeDetector")
	}
	f := p.change(t, alias)
	svg, err := json.Marshal(totpQR[strings.Index(totpQR, "<svg"):])
	if err != nil {
		t.Fatal(err)
	}
	p.x.Eval(t, tab, fmt.Sprintf(`async function () {
		document.body.innerHTML = %s;
		document.querySelector("svg").setAttribute("width", "300");
		await new Promise((drawn) => requestAnimationFrame(() => requestAnimationFrame(drawn)));
	}`, svg))
	f.scan(t)
	eventually(t, "the scanned secret", func() bool {
		_, got, kind, _ := f.inputs(t)
		return got == totpURI && kind == "password"
	})
	f.signsIn(t, tab)
}
