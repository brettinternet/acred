package cli

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/brettinternet/acred/internal/acrederr"
	"github.com/brettinternet/acred/internal/confirm"
	"github.com/brettinternet/acred/internal/vault"
)

// A client given an operation beyond its grant must not reach the store.
func TestOperationsOutsideTheGrant(t *testing.T) {
	deps := Dependencies{OpenStore: func(vault.Options) (vault.Store, error) {
		t.Fatal("the store was opened")
		return nil, nil
	}}
	account := vault.Account{
		Alias: "site", Origins: []string{"https://example.com"}, Password: "fake",
		CreatedVia: vault.CreatedViaMCP,
	}
	for name, g := range map[string]grant{"extension that denies": Dependencies{}.extensionGrant(saveDeny), "mcp": mcpGrant(savePolicy{}), "none": {}} {
		ops := operations{deps, g}
		if _, err := ops.save(t.Context(), account, false); !acrederr.IsCode(err, acrederr.NotPermitted) {
			t.Errorf("%s save = %v", name, err)
		}
		if err := ops.remove(t.Context(), "site"); !acrederr.IsCode(err, acrederr.NotPermitted) {
			t.Errorf("%s remove = %v", name, err)
		}
		if _, err := ops.setAgents(t.Context(), "site", vault.AgentsDeny); !acrederr.IsCode(err, acrederr.NotPermitted) {
			t.Errorf("%s edit = %v", name, err)
		}
		if _, err := ops.approveExport(t.Context()); !acrederr.IsCode(err, acrederr.NotPermitted) {
			t.Errorf("%s export = %v", name, err)
		}
	}
	if _, err := (operations{deps, tuiGrant}).approveExport(t.Context()); !acrederr.IsCode(err, acrederr.NotPermitted) {
		t.Errorf("terminal UI export = %v", err)
	}
}

// keepsOn is a store that does not look at its context, so that only the check
// of the approval stops a write.
type keepsOn struct{ *vault.MemoryStore }

func (s keepsOn) Metadata(ctx context.Context, alias string) ([]byte, error) {
	return s.MemoryStore.Metadata(context.WithoutCancel(ctx), alias)
}

func (s keepsOn) Put(ctx context.Context, alias string, metadata, secret []byte) error {
	return s.MemoryStore.Put(context.WithoutCancel(ctx), alias, metadata, secret)
}

func (s keepsOn) Lock(ctx context.Context) (func(), error) {
	return s.MemoryStore.Lock(context.WithoutCancel(ctx))
}

type confirms func() error

func (c confirms) Confirm(context.Context, confirm.Change) error { return c() }

// An approval that arrives when the time to answer is over, or the browser is
// gone, is no approval.
func TestLateApprovalChangesNothing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.MkdirAll(filepath.Join(home, ".acred", "run"), 0o700); err != nil {
		t.Fatal(err)
	}
	store := keepsOn{&vault.MemoryStore{}}
	ctx, end := context.WithCancel(t.Context())
	defer end()
	deps := Dependencies{
		OpenStore: func(vault.Options) (vault.Store, error) { return store, nil },
		Confirmer: confirms(func() error { end(); return nil }),
	}
	_, err := operations{deps, deps.extensionGrant(saveConfirm)}.save(ctx, vault.Account{
		Alias: "site", Origins: []string{"https://example.com"}, Password: "fake",
		CreatedVia: vault.CreatedViaExtension,
	}, false)
	if !acrederr.IsCode(err, acrederr.NotPermitted) {
		t.Fatalf("save = %v", err)
	}
	if records, err := store.List(t.Context()); err != nil || len(records) != 0 {
		t.Fatalf("stored %d accounts, %v", len(records), err)
	}
}
