package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"syscall"

	urfave "github.com/urfave/cli/v3"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/cdp"
	"github.com/brettinternet/acred/internal/extension"
	"github.com/brettinternet/acred/internal/fill"
	"github.com/brettinternet/acred/internal/vault"
)

const (
	statusOK   = "ok"
	statusWarn = "warn"
	statusFail = "fail"
)

// productShape is how a browser names itself, such as "Chrome/159.0.0.0". The
// text comes from whatever listens at the port, so nothing else is repeated.
var productShape = regexp.MustCompile(`^([A-Za-z0-9 ]{1,32})/([0-9.]{1,32})$`)

// errReported is returned by a command that failed and has already said why on
// stdout.
var errReported = errors.New("checks failed")

// errReportedUsage is errReported for a usage error.
var errReportedUsage = errors.New("usage error reported")

// check is one finding of doctor.
type check struct {
	Name    string         `json:"name"`
	Status  string         `json:"status"`
	Code    string         `json:"code,omitempty"`
	Message string         `json:"message"`
	Fix     string         `json:"fix,omitempty"`
	Details map[string]any `json:"details,omitempty"`
}

// ProbedBrowser is what doctor asks of a browser.
type ProbedBrowser interface {
	Product(ctx context.Context) (string, error)
	Pages(ctx context.Context) ([]fill.Page, error)
	io.Closer
}

func probeBrowser(ctx context.Context, binding Binding) (ProbedBrowser, error) {
	if binding.Extension != "" {
		client, err := extension.Dial(ctx, binding.Extension)
		if err != nil {
			return nil, err
		}
		return client, nil
	}
	client, err := binding.Probe(ctx)
	if err != nil {
		return nil, err
	}
	return client, nil
}

func doctorCommand(deps Dependencies, out io.Writer) *urfave.Command {
	return &urfave.Command{
		Name:  "doctor",
		Usage: "Check the configuration file, secret store, browser, and extension, and say how to fix what is wrong",
		Flags: append(bindingFlags(), storeFlag()),
		Action: func(ctx context.Context, cmd *urfave.Command) error {
			return runDoctor(ctx, cmd, deps, out)
		},
	}
}

// diagnose checks the configuration file, the selected store, the bound
// browser, the extension's manifests and instances, and that activity can be
// recorded, and nothing else. It
// reads no secret and writes nothing. readErr, if set, is why the store was
// just not listed, which is reported without asking it again.
func diagnose(ctx context.Context, deps Dependencies, binding Binding, bindingErr, readErr error) []check {
	file := configFrom(ctx)
	checks := []check{checkConfig(file)}
	// A broken file settles no setting, and none may fall back to its default.
	if file.problem == nil {
		checks = append(checks, checkStore(ctx, deps, readErr)...)
		checks = append(checks, checkBrowser(ctx, deps, binding, bindingErr))
		if c := checkExtension(ctx, file, deps.Confirmer != nil); c != nil {
			checks = append(checks, *c)
		}
		if c := checkActivity(deps.Activity); c != nil {
			checks = append(checks, *c)
		}
	}
	return checks
}

func runDoctor(ctx context.Context, cmd *urfave.Command, deps Dependencies, out io.Writer) error {
	if cmd.Args().Present() {
		return &usageError{msg: "doctor takes no arguments"}
	}
	// A bad command line is refused before the store is asked anything.
	binding, bindingErr := resolveBinding(ctx, cmd)
	if bindingErr != nil && acrederr.CodeOf(bindingErr) == "" {
		return bindingErr
	}
	deps, err := deps.selectStore(ctx, cmd)
	if err != nil {
		return err
	}
	checks := diagnose(ctx, deps, binding, bindingErr, nil)
	// An interrupted run has found nothing out.
	if err := ctx.Err(); err != nil {
		return err
	}

	if cmd.Bool("json") {
		err = writeJSON(out, map[string][]check{"checks": checks})
	} else {
		err = writeChecks(out, checks)
	}
	if err != nil {
		return err
	}
	if configFrom(ctx).problem != nil {
		return errReportedUsage
	}
	for _, c := range checks {
		if c.Status == statusFail {
			return errReported
		}
	}
	return nil
}

func writeChecks(w io.Writer, checks []check) error {
	var b strings.Builder
	for _, c := range checks {
		fmt.Fprintf(&b, "%-4s  %-9s  %s", c.Status, c.Name, c.Message)
		if c.Code != "" {
			fmt.Fprintf(&b, "  [%s]", c.Code)
		}
		b.WriteByte('\n')
		if c.Fix != "" {
			fmt.Fprintf(&b, "      fix: %s\n", c.Fix)
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// checkStore asks the selected store for a metadata listing, and checks its key
// if acred holds one. It never calls Get. Each account or token that cannot be
// read is a finding of its own. With readErr it reports that failure
// instead: a person who declined to unlock a keyring is not asked again.
func checkStore(ctx context.Context, deps Dependencies, readErr error) []check {
	selected := deps.store
	info := selected.Info()
	result := check{
		Name:   "store",
		Status: statusOK,
		Details: map[string]any{
			"store":       info.Name,
			"selected_by": selected.SelectedBy,
		},
	}
	source := selected.Setting
	if source == "" {
		source = selected.SelectedBy
	} else {
		result.Details["setting"] = selected.Setting
	}
	if info.SameUserAccess != "" {
		result.Details["same_user_access"] = info.SameUserAccess
		result.Details["atomic_replace"] = info.AtomicReplace
		result.Details["metadata_at_rest"] = info.MetadataAtRest
	}
	fileStore := info.Name == vault.StoreFile
	protection := ""
	if fileStore {
		result.Details["path"] = selected.Path
		if selected.KeyFile != "" {
			result.Details["key_file"] = selected.KeyFile
		}
		protection = "its accounts are only as protected as the key file"
		result.Details["protection"] = "that of the key file"
	}
	say := func(text string) { result.Message = fmt.Sprintf("%s (%s): %s", info.Name, source, text) }

	failed := func(err error) check {
		result := result
		result.Status, result.Code = statusFail, acrederr.StoreUnavailable
		text := "the store failed"
		_, unread := errors.AsType[*vault.UnreadableError](err)
		// The message of a store's own error is fixed text; any other is not shown,
		// but that of an item that cannot be read, which account list shows.
		if ae, ok := errors.AsType[*acrederr.Error](err); ok {
			result.Code, text = ae.Code, ae.Message
			if status, ok := ae.Details["os_status"]; ok {
				text = fmt.Sprintf("%s (OSStatus %v)", text, status)
			}
		} else if unread {
			// As account list has it: the store did answer.
			result.Code, text = payloadOf(err).Code, err.Error()
		}
		if remedy, ok := errors.AsType[*vault.Remedy](err); ok {
			text, result.Fix = remedy.Problem, remedy.Fix
		} else if !unread {
			result.Fix = storeFix(info, err)
			if !fileStore && noKeyring(err) && vault.Available(vault.StoreFile) {
				result.Fix += useFileStore
			}
		}
		result.Message = fmt.Sprintf("%s (%s): %s", info.Name, source, text)
		return result
	}

	accounts, err := deps.accounts()
	var listing vault.Listing
	switch {
	case readErr != nil:
		err = readErr
	case err == nil:
		// Decoding too, so that a damaged account is found.
		listing, err = accounts.List(ctx, "")
	}
	if err == nil && len(listing.Unreadable) > 0 {
		found := make([]check, len(listing.Unreadable))
		for i, u := range listing.Unreadable {
			found[i] = failed(&vault.UnreadableError{Err: u.Err})
		}
		return found
	}
	if err == nil {
		err = accounts.CheckKey()
	}
	if err != nil {
		return []check{failed(err)}
	}
	switch {
	case fileStore:
		say("answers a metadata listing; " + protection + " " + selected.KeyFile +
			", and any process that can read it can read a token")
	case info.SameUserAccess == "denied":
		say("answers a metadata listing; keeps a stored token from other processes of your user")
	default:
		say("answers a metadata listing; other processes of your user can read a token")
	}
	return []check{result}
}

// noKeyring reports that there is no keyring to use, unlike one that is locked
// or refuses.
func noKeyring(err error) bool {
	return slices.ContainsFunc([]error{
		vault.ErrUnsigned, vault.ErrNoKeychain, vault.ErrNoBus, vault.ErrNoProvider, vault.ErrNoCollection, vault.ErrNoAnswer,
	}, func(cause error) bool { return errors.Is(err, cause) })
}

// useFileStore is the other way out on a machine with no keyring.
const useFileStore = "; on a machine with no keyring, use the file store instead: set " + storeEnv + "=" + vault.StoreFile +
	" and " + storeKeyEnv + " to a file made with (umask 077; openssl rand -base64 32 > FILE)"

// unlockKeyring unlocks GNOME Keyring's keyring named login without a display,
// creating it if there is none. It names bash, whose read it needs, so that it
// can be pasted into any shell.
const unlockKeyring = "`bash -c 'IFS= read -rsp \"Keyring password: \" p && printf %s \"$p\" | gnome-keyring-daemon --replace --daemonize --unlock --components=secrets'`"

// loginOnly is what unlockKeyring cannot do.
const loginOnly = "; that opens only the keyring named login, so unlock another default keyring, or make login the default, in your keyring manager"

// storeFix says what to do about a store failure.
func storeFix(info vault.StoreInfo, err error) string {
	const desktop = "log in to this Mac's desktop, not only over SSH, then run acred doctor there"
	switch {
	case errors.Is(err, vault.ErrUnsigned):
		return "run a signed acred.app: in a source checkout on a machine with the project's Developer ID identity, run `task cli:build` and use bin/acred"
	case errors.Is(err, vault.ErrNoKeychain), errors.Is(err, vault.ErrLocked), errors.Is(err, vault.ErrAccessDenied):
		return desktop
	case errors.Is(err, vault.ErrNoBus):
		return "run acred in a desktop session; on a headless machine, run `dbus-run-session -- bash`, then in that shell " + unlockKeyring + loginOnly
	case errors.Is(err, vault.ErrNoProvider):
		return "install GNOME Keyring and run `gnome-keyring-daemon --start --components=secrets`, or enable the Secret Service in KWallet"
	case errors.Is(err, vault.ErrNoCollection):
		return "create a password keyring in your keyring manager and set it as the default; without a display, run " + unlockKeyring + loginOnly
	case errors.Is(err, vault.ErrNotUnlocked):
		return "run `acred doctor` again and enter the keyring password at its prompt; without a display, run " + unlockKeyring + loginOnly
	case info.Name == "secret-service":
		// A hung daemon answers no request to make way, so it has to be ended.
		return "end the keyring service, for GNOME Keyring with `pkill -KILL -u \"$(id -u)\" gnome-keyring-d`, then run `acred doctor` again, which starts it anew or says how"
	case info.Name == "keychain":
		return desktop
	default:
		return "run acred on macOS or Linux"
	}
}

// checkBrowser connects to the bound browser and counts its pages. bindingErr
// is why the binding was refused, if it was. No page URL or title, and no text
// from a failed connection, reaches the result.
func checkBrowser(ctx context.Context, deps Dependencies, binding Binding, bindingErr error) check {
	source := binding.Setting
	if source == "" {
		source = binding.SelectedBy
	}
	result := check{Name: "browser", Status: statusOK, Details: map[string]any{"selected_by": binding.SelectedBy}}
	if binding.Setting != "" {
		result.Details["setting"] = binding.Setting
	}
	var bound string
	switch {
	case bindingErr != nil:
		bound = "CDP endpoint"
	case binding.Extension != "":
		bound = binding.Extension
		result.Details["extension"] = bound
	case binding.Endpoint != nil:
		bound = binding.Endpoint.String()
		result.Details["cdp_endpoint"] = bound
	default:
		bound = binding.Profile.Dir
		result.Details["user_data_dir"] = bound
	}
	say := func(text string) { result.Message = fmt.Sprintf("%s (%s): %s", bound, source, text) }
	fail := func(text, fix string) check {
		result.Status, result.Code, result.Fix = statusFail, acrederr.BrowserUnavailable, fix
		say(text)
		return result
	}

	if bindingErr != nil {
		return fail("the host is not loopback",
			"set "+binding.Setting+" to a loopback endpoint such as http://127.0.0.1:9222; the port of a browser on another machine can be forwarded to this one with SSH")
	}

	probeCtx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	browser, err := deps.ProbeBrowser(probeCtx, binding)
	var pages []fill.Page
	if err == nil {
		defer func() { _ = browser.Close() }()
		pages, err = browser.Pages(probeCtx)
	}
	if err != nil {
		if binding.Extension != "" {
			text := "no browser answers through the extension of that name"
			if m, ok := errors.AsType[*extension.Mismatch](err); ok {
				text = m.Error()
			}
			return fail(text, extension.Fix(err))
		}
		return fail(browserFailure(binding.Binding, err))
	}

	result.Details["pages"] = len(pages)
	open := fmt.Sprintf("%d open pages", len(pages))
	if len(pages) == 1 {
		open = "1 open page"
	}
	raw, err := browser.Product(probeCtx)
	product := productShape.FindStringSubmatch(raw)
	if err != nil {
		// A busy browser can fail this, which says nothing against it.
		result.Status = statusWarn
		say("answers, but its version request failed or timed out, " + open)
		return result
	}
	if product == nil {
		result.Status = statusWarn
		result.Fix = "if fills fail, bind acred to a Chromium-based browser with --" + userDataDirFlag + " or --" + endpointFlag
		say("answers but does not say what browser it is, " + open)
		return result
	}
	result.Details["product"], result.Details["version"] = product[1], product[2]
	say(product[1] + " " + product[2] + ", " + open)
	return result
}

// browserFailure says why the bound browser did not answer, and what to do.
func browserFailure(binding cdp.Binding, err error) (string, string) {
	if binding.Endpoint == nil {
		flags := "--user-data-dir=" + vault.ShellQuote(binding.Profile.Dir) + " --remote-debugging-port=0"
		start := "start the browser with " + flags
		restart := "quit any browser using this profile, then " + start
		setting := binding.Setting
		if setting == "" {
			setting = "--" + userDataDirFlag
		}
		elsewhere := "choose another directory with " + setting
		switch {
		case errors.Is(err, cdp.ErrNotDirectory):
			return "the profile path is not a directory", elsewhere
		case errors.Is(err, cdp.ErrNoAccess):
			return "acred may not read the profile", "give your user permission to read that path, or " + elsewhere
		case errors.Is(err, cdp.ErrNoProfile):
			return "there is no profile directory, so no browser was started with it", start
		case errors.Is(err, cdp.ErrNoActivePort):
			return "the profile has no DevToolsActivePort: no browser with a debugging port is using it", restart
		case errors.Is(err, cdp.ErrBadActivePort):
			return "DevToolsActivePort cannot be read", restart
		case errors.Is(err, cdp.ErrStaleBrowser):
			return "nothing listens at the port in DevToolsActivePort", restart
		case errors.Is(err, cdp.ErrOtherListener):
			return "what listens at the port in DevToolsActivePort is not the browser that wrote it", restart
		case isDialError(err):
			return "the connection to the browser's debugging port could not be made", "allow acred to connect to loopback, which a sandbox or firewall may block"
		default:
			return "the browser did not answer", restart
		}
	}
	port := endpointPort(binding.Endpoint)
	start := "start the browser with --remote-debugging-port=" + port + " and a --user-data-dir of its own"
	// A new browser has a new WebSocket URL, and one that listens on IPv4 only
	// is not reached at [::1].
	address := binding.Endpoint.String()
	if strings.HasPrefix(address, "ws:") || strings.HasPrefix(address, "http://[") {
		start += ", then set " + binding.Setting + " to http://127.0.0.1:" + port
	}
	switch {
	case errors.Is(err, syscall.ECONNREFUSED):
		return "the connection was refused", start
	case isDialError(err):
		return "the connection could not be made", "allow acred to connect to loopback port " + port + ", which a sandbox or firewall may block"
	default:
		message := "no browser answered there"
		if strings.HasPrefix(address, "ws:") {
			message += "; the WebSocket URL may be from an earlier launch"
		}
		return message,
			"set " + binding.Setting + " to the http:// address of a browser's debugging port, or " + start
	}
}

// isDialError reports that no connection was made at all.
func isDialError(err error) bool {
	op, ok := errors.AsType[*net.OpError](err)
	return ok && op.Op == "dial"
}

// endpointPort is the port the endpoint names, which its scheme implies if absent.
func endpointPort(e *cdp.Endpoint) string {
	if u, err := url.Parse(e.String()); err == nil && u.Port() != "" {
		return u.Port()
	}
	return "80"
}
