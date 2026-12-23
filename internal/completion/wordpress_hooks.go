package completion

import (
	frameworkwordpress "github.com/Tusk-PHP/lsp/internal/framework/wordpress"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

// SetWordPressHooks gives completion the hooks a WordPress project fires, for
// the names add_action(), apply_filters() and the like take.
func (p *Provider) SetWordPressHooks(hooks *frameworkwordpress.Hooks) {
	p.wordpressHooks = hooks
}

// completeWordPressHooks offers the hooks whose names start with what is typed
// before the cursor at pos, each replacing that text: for a function that
// works on filters the filters first, else the actions.
func (p *Provider) completeWordPressHooks(name frameworkwordpress.HookNameArg, pos protocol.Position) []protocol.CompletionItem {
	hooks := p.wordpressHooks.StartingWith(name.Partial)
	typed := protocol.Range{Start: protocol.Position{Line: pos.Line, Character: pos.Character - len(name.Partial)}, End: pos}
	items := make([]protocol.CompletionItem, 0, len(hooks))
	for _, hook := range hooks {
		detail := "action"
		if hook.Filter && (name.Filter || !hook.Action) {
			detail = "filter"
		}
		order := "0"
		if (detail == "filter") != name.Filter {
			order = "1"
		}
		items = append(items, protocol.CompletionItem{
			Label:      hook.Name,
			Kind:       protocol.CompletionItemKindEvent,
			Detail:     detail,
			SortText:   order + hook.Name,
			Deprecated: hook.Deprecated,
			TextEdit:   &protocol.TextEdit{Range: typed, NewText: hook.Name},
		})
	}
	return items
}
