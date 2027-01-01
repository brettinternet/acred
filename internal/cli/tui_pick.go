package cli

import (
	"context"
	"strings"
	"unicode"

	"github.com/brettinternet/acred/internal/managers"
	"github.com/brettinternet/acred/internal/tui"
	"github.com/brettinternet/acred/internal/vault"
)

func (c tuiClient) Managers() []string { return managers.Installed() }

// Items are the logins of manager, their sites held to the rule for typed ones.
func (c tuiClient) Items(ctx context.Context, manager string) ([]managers.Item, error) {
	return managers.List(ctx, manager, func(site string) (string, error) { return c.Site(site, false) })
}

// Pick makes the commands of an item, and a name for its account.
func (c tuiClient) Pick(ctx context.Context, item managers.Item) (tui.Picked, error) {
	var none tui.Picked
	commands, err := item.Commands(ctx)
	if err != nil {
		return none, err
	}
	accounts, err := c.deps.accounts()
	if err != nil {
		return none, drawable(err)
	}
	// The item's name, and else its first site's. With neither there is none to give.
	var base string
	switch title := strings.Join(strings.Fields(item.Name), "-"); {
	case strings.ContainsFunc(title, func(r rune) bool {
		return r <= unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r))
	}):
		base = vault.SuggestName(title)
	case len(item.Sites) > 0:
		base = suggestedAlias(item.Sites[0])
	default:
		return tui.Picked{Commands: commands}, nil
	}
	name, err := freeName(ctx, accounts, base)
	if err != nil {
		return none, drawable(err)
	}
	return tui.Picked{Name: name, Commands: commands}, nil
}
