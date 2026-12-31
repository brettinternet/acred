package cli

import (
	"testing"

	"github.com/brettinternet/acred/internal/acrederr"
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
	}
}
