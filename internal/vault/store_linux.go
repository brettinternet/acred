//go:build linux

package vault

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/godbus/dbus/v5"
)

const (
	ssName       = "org.freedesktop.secrets"
	ssPath       = dbus.ObjectPath("/org/freedesktop/secrets")
	ssService    = "org.freedesktop.Secret.Service"
	ssCollection = "org.freedesktop.Secret.Collection"
	ssItem       = "org.freedesktop.Secret.Item"
	ssSession    = "org.freedesktop.Secret.Session"
	ssPrompt     = "org.freedesktop.Secret.Prompt"
	noPrompt     = dbus.ObjectPath("/")

	attrApplication = "application"
	attrAlias       = "alias"
	attrMetadata    = "metadata"
	application     = "acred"

	// searchAttempts bounds how often a read starts over because another acred
	// removed an item between the search and the read.
	searchAttempts = 10
	// callTimeout bounds connecting and every call, none of which waits for the
	// user. It matches D-Bus's default, long enough to activate a provider.
	callTimeout = 25 * time.Second
	// promptTimeout bounds a prompt that is never answered: gnome-keyring can
	// leave a queued one without a Completed signal, as can a provider that exits.
	promptTimeout = 2 * time.Minute
	// aliasAttempts and aliasDelay bound the wait for gnome-keyring to register
	// a new connection; see unlock.
	aliasAttempts = 10
	aliasDelay    = 20 * time.Millisecond
)

var (
	errPromptDismissed = errors.New("vault: Secret Service prompt dismissed")
	errNoCollection    = errors.New("vault: no default Secret Service collection")
)

// secretClient is the part of the Secret Service the store uses, limited to the
// default collection.
type secretClient interface {
	unlock(ctx context.Context) error
	search(ctx context.Context, attrs map[string]string) ([]dbus.ObjectPath, error)
	locked(ctx context.Context) (bool, error)
	attributes(ctx context.Context, item dbus.ObjectPath) (map[string]string, error)
	secret(ctx context.Context, item dbus.ObjectPath) ([]byte, error)
	// create replaces only an item whose attributes are identical.
	create(ctx context.Context, label string, attrs map[string]string, secret []byte) (dbus.ObjectPath, error)
	delete(ctx context.Context, item dbus.ObjectPath) error
	close()
}

// secretServiceStore keeps each account as one item in the default collection.
// Every operation has its own connection, so there is nothing to close.
type secretServiceStore struct {
	saveLock
	dial func(context.Context) (secretClient, error)
}

// PlatformStore describes the store Open opens.
func PlatformStore() StoreInfo {
	return StoreInfo{
		Name:           StoreSecretService,
		SameUserAccess: "allowed while the keyring is unlocked",
		MetadataAtRest: "as the keyring provider stores it",
	}
}

func newPlatformStore() (Store, error) { return &secretServiceStore{dial: dialSecretService}, nil }

type secretItem struct {
	path  dbus.ObjectPath
	attrs map[string]string
	saved time.Time
}

// List returns the newest item's metadata for every alias.
func (s *secretServiceStore) List(ctx context.Context) ([]Record, error) {
	var records []Record
	err := s.with(ctx, func(c secretClient) error {
		items, err := findItems(ctx, c, map[string]string{attrApplication: application})
		if err != nil {
			return err
		}
		seen := make(map[string]bool)
		for _, it := range items { // newest first
			alias := it.attrs[attrAlias]
			if !seen[alias] {
				seen[alias] = true
				records = append(records, Record{Alias: alias, Metadata: []byte(it.attrs[attrMetadata])})
			}
		}
		slices.SortFunc(records, func(a, b Record) int { return strings.Compare(a.Alias, b.Alias) })
		return nil
	})
	if err != nil {
		return nil, err
	}
	return records, nil
}

// Metadata returns the newest item's metadata without reading its secret.
func (s *secretServiceStore) Metadata(ctx context.Context, alias string) ([]byte, error) {
	var metadata []byte
	err := s.with(ctx, func(c secretClient) error {
		items, err := findItems(ctx, c, aliasAttributes(alias))
		if err != nil {
			return err
		}
		if len(items) == 0 {
			return ErrNotFound
		}
		metadata = []byte(items[0].attrs[attrMetadata])
		return nil
	})
	return metadata, err
}

// Get reads the metadata and secret of the newest item.
func (s *secretServiceStore) Get(ctx context.Context, alias string) ([]byte, []byte, error) {
	var metadata, secret []byte
	err := s.with(ctx, func(c secretClient) error {
		for attempt := 1; ; attempt++ {
			items, err := findItems(ctx, c, aliasAttributes(alias))
			if err != nil {
				return err
			}
			if len(items) == 0 {
				return ErrNotFound
			}
			value, err := c.secret(ctx, items[0].path)
			if isGone(err) && attempt < searchAttempts {
				continue
			}
			if err != nil {
				return err
			}
			metadata, secret = []byte(items[0].attrs[attrMetadata]), value
			return nil
		}
	})
	return metadata, secret, err
}

// Put creates the new item before deleting the others, so an interruption
// leaves a complete account. It deletes only items that existed before the
// create, so two concurrent Puts cannot delete each other's item.
func (s *secretServiceStore) Put(ctx context.Context, alias string, metadata, secret []byte) error {
	return s.write(ctx, "save", alias, func(ctx context.Context, c secretClient, old []secretItem) error {
		attrs := aliasAttributes(alias)
		attrs[attrMetadata] = string(metadata)
		created, err := c.create(ctx, application+": "+alias, attrs, secret)
		if err != nil {
			err = storeError(ctx, err)
			if errors.Is(err, ErrNoAnswer) {
				return unanswered(ctx, c, alias, string(metadata), false, err)
			}
			return err
		}
		old = slices.DeleteFunc(old, func(it secretItem) bool { return it.path == created })
		if err := deleteItems(ctx, c, alias, old); err != nil {
			const remedy = "; save again, or restart GNOME Keyring or KWallet"
			// A restore writes an earlier saved_at.
			later := len(old) > 0 && old[0].saved.After(savedAt(string(metadata)))
			// An unanswered removal may have been carried out, or yet be.
			if mapped := storeError(ctx, err); errors.Is(mapped, ErrNoAnswer) {
				return unanswered(ctx, c, alias, string(metadata), later, mapped)
			}
			// The newest of the others is removed last, so it is still there.
			if later {
				return &acrederr.Error{Code: acrederr.StoreUnavailable, Err: fmt.Errorf("%w: %w", errOutranked, err),
					Message: "the item was saved, but one saved later is still in use, since it could not be " +
						"removed from the keyring" + remedy}
			}
			return &acrederr.Error{
				Code: acrederr.StoreUnavailable,
				Message: "what was saved is in use, but an older item could not be removed " +
					"from the keyring" + remedy,
				Err: fmt.Errorf("%w: %w", ErrSaved, err),
			}
		}
		return nil
	})
}

// unanswered is the failure err of a save in which the keyring did not answer a
// create, or the removal of an older item (see noAnswer). Either may have been carried
// out, or may yet be, so it says which item is in use as far as a look at the
// keyring tells. removingLater says that the removal was of items saved later
// than this one.
func unanswered(ctx context.Context, c secretClient, alias, metadata string, removingLater bool, err error) error {
	items, lookErr := look(ctx, c, alias)
	var message string
	cause := ErrUnsettled
	// Where the item is among them, newest first.
	at := slices.IndexFunc(items, func(it secretItem) bool { return it.attrs[attrMetadata] == metadata })
	switch {
	case lookErr != nil:
		then := "then open the account in acred tui to see what it holds, or save it again"
		if strings.HasPrefix(alias, tokenPrefix) {
			then = "then save the token again"
		}
		message = late + ", so whether what was being saved is in use is not known; " + restart + ", " + then
	case at == 0:
		message = late + ", but it holds what was saved, which is in use"
		if len(items) > 1 {
			message += ", and still holds an older item"
		}
		message += "; " + restart
		cause = ErrSaved
	case at > 0:
		later := "one saved later is in use"
		cause = errOutranked
		if removingLater {
			later += " now and may still be removed"
			cause = ErrUnsettled
		}
		message = late + ", but it holds what was saved; " + later + "; " + restart + ", then save again"
	default:
		holds := "it holds nothing under this name"
		if len(items) > 0 {
			holds = "what it held before is in use"
		}
		message = late + " and did not hold what was being saved when asked again, so " + holds +
			", though it may still save it; " + restart + ", then save again"
	}
	return &acrederr.Error{Code: acrederr.StoreUnavailable, Message: message, Err: fmt.Errorf("%w: %w", cause, err)}
}

// What an error says of a call that the keyring did not answer.
const (
	late    = "the Secret Service did not answer"
	restart = "restart the keyring service (GNOME Keyring or KWallet)"
)

// look is what the keyring holds of the alias, newest first, after a call that it
// did not answer.
func look(ctx context.Context, c secretClient, alias string) ([]secretItem, error) {
	items, err := findItems(ctx, c, aliasAttributes(alias))
	if err != nil {
		return nil, err
	}
	// A service started anew for one that died is locked, and shows no items.
	locked, err := c.locked(ctx)
	if locked {
		err = ErrNotUnlocked
	}
	return items, err
}

// unremoved is the failure err of a removal that the keyring did not answer, and
// may have carried out, or may yet. It says whether the item is still there, as
// far as a look at the keyring tells.
func unremoved(ctx context.Context, c secretClient, alias string, err error) error {
	kind, list := itemKind(alias), "acred account list"
	if strings.HasPrefix(alias, tokenPrefix) {
		list = "acred token list"
	}
	var message string
	switch items, lookErr := look(ctx, c, alias); {
	case lookErr != nil:
		message = late + ", so whether the " + kind + " is still there is not known; " + restart +
			", then see with " + list + ", and remove it again if it is listed"
	case len(items) == 0:
		message = late + ", but it no longer holds the " + kind + ", which is removed; " + restart
	default:
		message = late + " and still holds the " + kind + " when asked again, though it may still remove it; " +
			restart + ", then remove it again"
	}
	return &acrederr.Error{Code: acrederr.StoreUnavailable, Message: message, Err: err}
}

// Delete removes every item for the alias.
func (s *secretServiceStore) Delete(ctx context.Context, alias string) error {
	return s.write(ctx, "removal", alias, func(ctx context.Context, c secretClient, items []secretItem) error {
		if len(items) == 0 {
			return ErrNotFound
		}
		err := deleteItems(ctx, c, alias, items)
		if mapped := storeError(ctx, err); errors.Is(mapped, ErrNoAnswer) {
			return unremoved(ctx, c, alias, mapped)
		}
		return err
	})
}

// write runs change, a save or a removal named by what, on the alias's items. A
// call cancelled before change begins says that nothing changed. Once begun it
// ends, whether or not ctx is cancelled; each call and prompt still has a time
// limit of its own.
func (s *secretServiceStore) write(
	ctx context.Context, what, alias string,
	change func(ctx context.Context, c secretClient, items []secretItem) error,
) error {
	begun := false
	err := s.with(ctx, func(c secretClient) error {
		items, err := findItems(ctx, c, aliasAttributes(alias))
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		begun = true
		ctx := context.WithoutCancel(ctx)
		// Mapped here, where the caller's cancel does not hide it.
		return storeError(ctx, change(ctx, c, items))
	})
	switch {
	case begun || err == nil:
		return err
	case ctx.Err() != nil && errors.Is(err, ctx.Err()):
		err = fmt.Errorf("the %s was cancelled before it wrote, so nothing changed: %w", what, err)
	case errors.Is(err, ErrNoAnswer):
		err = prefixed(fmt.Sprintf("the %s did not begin, so nothing changed", what), err)
	}
	return notBegun{err}
}

// with runs fn on an unlocked client and maps its failure.
func (s *secretServiceStore) with(ctx context.Context, fn func(secretClient) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c, err := s.dial(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return storeError(ctx, err)
	}
	defer c.close()
	if err := c.unlock(ctx); err != nil {
		return storeError(ctx, err)
	}
	return storeError(ctx, fn(c))
}

func aliasAttributes(alias string) map[string]string {
	return map[string]string{attrApplication: application, attrAlias: alias}
}

// findItems returns the matching items, newest saved_at first.
func findItems(ctx context.Context, c secretClient, attrs map[string]string) ([]secretItem, error) {
	for attempt := 1; ; attempt++ {
		paths, err := c.search(ctx, maps.Clone(attrs))
		if err != nil {
			return nil, err
		}
		items := make([]secretItem, 0, len(paths))
		var gone error
		for _, path := range paths {
			a, err := c.attributes(ctx, path)
			if isGone(err) {
				gone = err
				continue
			}
			if err != nil {
				return nil, err
			}
			items = append(items, secretItem{path: path, attrs: a, saved: savedAt(a[attrMetadata])})
		}
		// An item that vanished may have been replaced by one the search missed.
		if gone != nil {
			if attempt < searchAttempts {
				continue
			}
			// Part of the items would pass for all of them.
			return nil, fmt.Errorf("vault: items kept vanishing: %w", gone)
		}
		slices.SortStableFunc(items, func(a, b secretItem) int { return b.saved.Compare(a.saved) })
		return items, nil
	}
}

// savedAt reads when an item was saved; an unreadable time sorts oldest.
func savedAt(metadata string) time.Time {
	var m struct {
		SavedAt time.Time `json:"saved_at"`
	}
	if json.Unmarshal([]byte(metadata), &m) != nil {
		return time.Time{}
	}
	return m.SavedAt
}

// deleteItems deletes items sorted newest first, oldest first, so that an
// interruption never brings back an older one. An item reported gone counts as
// deleted only if a search no longer lists it.
func deleteItems(ctx context.Context, c secretClient, alias string, items []secretItem) error {
	var gone []dbus.ObjectPath
	var goneErr error
	for _, it := range slices.Backward(items) {
		err := c.delete(ctx, it.path)
		if isGone(err) {
			gone, goneErr = append(gone, it.path), err
		} else if err != nil {
			return err
		}
	}
	if goneErr == nil {
		return nil
	}
	listed, err := c.search(ctx, aliasAttributes(alias))
	if err != nil {
		return err
	}
	if slices.ContainsFunc(gone, func(path dbus.ObjectPath) bool { return slices.Contains(listed, path) }) {
		return fmt.Errorf("vault: item still listed after delete: %w", goneErr)
	}
	return nil
}

func dbusErrorName(err error) string {
	if e, ok := errors.AsType[dbus.Error](err); ok {
		return e.Name
	}
	return ""
}

// isGone reports that an item no longer exists.
func isGone(err error) bool {
	switch dbusErrorName(err) {
	// gnome-keyring answers UnknownMethod for a deleted item's path.
	case "org.freedesktop.Secret.Error.NoSuchObject", "org.freedesktop.DBus.Error.UnknownObject",
		"org.freedesktop.DBus.Error.UnknownMethod":
		return true
	}
	return false
}

// noAnswer reports that a call got no answer from the service itself, so that
// it may have been carried out: the time limit ran out, the service left the bus
// before it replied, or the connection closed.
func noAnswer(err error) bool {
	_, broken := errors.AsType[*net.OpError](err)
	return broken || dbusErrorName(err) == "org.freedesktop.DBus.Error.NoReply" ||
		errors.Is(err, context.DeadlineExceeded) || errors.Is(err, dbus.ErrClosed) ||
		errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}

func storeError(ctx context.Context, err error) error {
	switch {
	case err == nil, errors.Is(err, ErrNotFound), acrederr.CodeOf(err) != "":
		return err
	case errors.Is(err, errPromptDismissed), dbusErrorName(err) == "org.freedesktop.Secret.Error.IsLocked":
		return &acrederr.Error{Code: acrederr.StoreDenied, Message: "the keyring was not unlocked; unlock it and retry", Err: fmt.Errorf("%w: %w", ErrNotUnlocked, err)}
	case ctx.Err() != nil:
		return ctx.Err()
	}
	message := "the Secret Service failed; try again, or restart GNOME Keyring or KWallet"
	cause := err
	switch name := dbusErrorName(err); {
	case noAnswer(err):
		cause = fmt.Errorf("%w: %w", ErrNoAnswer, err)
		message = "the Secret Service did not answer; restart the keyring service (GNOME Keyring or KWallet)"
	case errors.Is(err, errNoCollection):
		cause = fmt.Errorf("%w: %w", ErrNoCollection, err)
		message = "the keyring has no default collection; create one with your keyring manager"
	case name == "org.freedesktop.DBus.Error.ServiceUnknown", name == "org.freedesktop.DBus.Error.NameHasNoOwner",
		strings.HasPrefix(name, "org.freedesktop.DBus.Error.Spawn."):
		cause = fmt.Errorf("%w: %w", ErrNoProvider, err)
		message = "no Secret Service provider is running; start GNOME Keyring or KWallet"
	}
	return &acrederr.Error{Code: acrederr.StoreUnavailable, Message: message, Err: cause}
}

// dbusClient is a secretClient on the session bus. Secrets cross the local,
// per-user bus socket in a "plain" session; the spec's only encrypted transport
// is 1024-bit DH with AES-128.
type dbusClient struct {
	conn       *dbus.Conn
	session    dbus.ObjectPath
	collection dbus.ObjectPath
}

type dbusSecret struct {
	Session     dbus.ObjectPath
	Parameters  []byte
	Value       []byte
	ContentType string
}

func dialSecretService(ctx context.Context) (secretClient, error) {
	// Without an address godbus would try to launch a bus of its own.
	address := os.Getenv("DBUS_SESSION_BUS_ADDRESS")
	unavailable := func(err error) error {
		return &acrederr.Error{
			Code:    acrederr.StoreUnavailable,
			Message: "cannot reach the D-Bus session bus; set DBUS_SESSION_BUS_ADDRESS by running inside a desktop session or dbus-run-session",
			Err:     fmt.Errorf("%w: %w", ErrNoBus, err),
		}
	}
	if address == "" {
		return nil, unavailable(errors.New("DBUS_SESSION_BUS_ADDRESS is not set"))
	}
	connectCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	conn, err := connectBus(connectCtx, address)
	if err != nil {
		return nil, unavailable(err)
	}
	return &dbusClient{conn: conn}, nil
}

// openSession opens the session that secrets travel in, on first use.
func (c *dbusClient) openSession(ctx context.Context) error {
	if c.session != "" {
		return nil
	}
	var output dbus.Variant
	return c.call(ctx, ssPath, ssService+".OpenSession", "plain", dbus.MakeVariant("")).Store(&output, &c.session)
}

// connectBus is dbus.Connect bounded by ctx. dbus.WithContext would instead
// close the connection on cancellation, before a prompt could be dismissed.
func connectBus(ctx context.Context, address string) (*dbus.Conn, error) {
	conn, err := dbus.Dial(address)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	err = conn.Auth(nil)
	if err == nil {
		err = conn.Hello()
	}
	if !stop() {
		err = ctx.Err()
	}
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

func (c *dbusClient) call(ctx context.Context, path dbus.ObjectPath, method string, args ...any) *dbus.Call {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	return c.conn.Object(ssName, path).CallWithContext(ctx, method, 0, args...)
}

func (c *dbusClient) close() {
	if c.session != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = c.call(ctx, c.session, ssSession+".Close").Err
	}
	_ = c.conn.Close()
}

// unlock finds and unlocks the default collection. It must come first:
// gnome-keyring registers a new connection from an idle callback that the
// connection's first calls can overtake. Until then ReadAlias finds nothing, and
// OpenSession aborts the daemon. Finding the collection proves registration.
func (c *dbusClient) unlock(ctx context.Context) error {
	for attempt := 1; ; attempt++ {
		if err := c.call(ctx, ssPath, ssService+".ReadAlias", "default").Store(&c.collection); err != nil {
			return err
		}
		if c.collection != noPrompt {
			break
		}
		if attempt == aliasAttempts {
			return errNoCollection
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(aliasDelay):
		}
	}
	var unlocked []dbus.ObjectPath
	var prompt dbus.ObjectPath
	if err := c.call(ctx, ssPath, ssService+".Unlock", []dbus.ObjectPath{c.collection}).Store(&unlocked, &prompt); err != nil {
		return err
	}
	_, err := c.prompt(ctx, prompt)
	return err
}

// prompt runs a Secret Service prompt, if one is needed, and waits for it.
func (c *dbusClient) prompt(ctx context.Context, path dbus.ObjectPath) (dbus.Variant, error) {
	var result dbus.Variant
	if path == noPrompt {
		return result, nil
	}
	caller := ctx
	ctx, cancel := context.WithTimeout(ctx, promptTimeout)
	defer cancel()
	match := []dbus.MatchOption{dbus.WithMatchObjectPath(path), dbus.WithMatchInterface(ssPrompt), dbus.WithMatchMember("Completed")}
	if err := c.conn.AddMatchSignalContext(ctx, match...); err != nil {
		return result, err
	}
	signals := make(chan *dbus.Signal, 16)
	c.conn.Signal(signals)
	defer c.conn.RemoveSignal(signals)
	if err := c.call(ctx, path, ssPrompt+".Prompt", "").Err; err != nil {
		return result, err
	}
	for {
		select {
		case <-ctx.Done():
			dismissCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = c.call(dismissCtx, path, ssPrompt+".Dismiss").Err
			if err := caller.Err(); err != nil {
				return result, err
			}
			return result, errPromptDismissed
		case signal, ok := <-signals:
			if !ok {
				return result, fmt.Errorf("vault: %w during a prompt", dbus.ErrClosed)
			}
			if signal.Path != path || signal.Name != ssPrompt+".Completed" {
				continue
			}
			var dismissed bool
			if err := dbus.Store(signal.Body, &dismissed, &result); err != nil {
				return result, err
			}
			if dismissed {
				return result, errPromptDismissed
			}
			return result, nil
		}
	}
}

func (c *dbusClient) search(ctx context.Context, attrs map[string]string) ([]dbus.ObjectPath, error) {
	var items []dbus.ObjectPath
	err := c.call(ctx, c.collection, ssCollection+".SearchItems", attrs).Store(&items)
	return items, err
}

func (c *dbusClient) locked(ctx context.Context) (bool, error) {
	var value dbus.Variant
	if err := c.call(ctx, c.collection, "org.freedesktop.DBus.Properties.Get", ssCollection, "Locked").Store(&value); err != nil {
		return false, err
	}
	var locked bool
	err := value.Store(&locked)
	return locked, err
}

func (c *dbusClient) attributes(ctx context.Context, item dbus.ObjectPath) (map[string]string, error) {
	var value dbus.Variant
	if err := c.call(ctx, item, "org.freedesktop.DBus.Properties.Get", ssItem, "Attributes").Store(&value); err != nil {
		return nil, err
	}
	var attrs map[string]string
	err := value.Store(&attrs)
	return attrs, err
}

func (c *dbusClient) secret(ctx context.Context, item dbus.ObjectPath) ([]byte, error) {
	if err := c.openSession(ctx); err != nil {
		return nil, err
	}
	var secret dbusSecret
	err := c.call(ctx, item, ssItem+".GetSecret", c.session).Store(&secret)
	return secret.Value, err
}

func (c *dbusClient) create(ctx context.Context, label string, attrs map[string]string, value []byte) (dbus.ObjectPath, error) {
	if err := c.openSession(ctx); err != nil {
		return "", err
	}
	properties := map[string]dbus.Variant{
		ssItem + ".Label":      dbus.MakeVariant(label),
		ssItem + ".Attributes": dbus.MakeVariant(attrs),
	}
	secret := dbusSecret{Session: c.session, Parameters: []byte{}, Value: value, ContentType: "application/json"}
	var item, prompt dbus.ObjectPath
	if err := c.call(ctx, c.collection, ssCollection+".CreateItem", properties, secret, true).Store(&item, &prompt); err != nil {
		return "", err
	}
	if prompt == noPrompt {
		return item, nil
	}
	result, err := c.prompt(ctx, prompt)
	if err != nil {
		return "", err
	}
	err = result.Store(&item)
	return item, err
}

func (c *dbusClient) delete(ctx context.Context, item dbus.ObjectPath) error {
	var prompt dbus.ObjectPath
	if err := c.call(ctx, item, ssItem+".Delete").Store(&prompt); err != nil {
		return err
	}
	_, err := c.prompt(ctx, prompt)
	return err
}
