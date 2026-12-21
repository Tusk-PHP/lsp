package completion

import (
	frameworkshopware "github.com/Tusk-PHP/lsp/internal/framework/shopware"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

// completeShopwareConfigKeys offers the settings whose key starts with what
// is typed before the cursor at pos, each replacing that text.
func (p *Provider) completeShopwareConfigKeys(ctx *frameworkshopware.ConfigKeyContext, pos protocol.Position) []protocol.CompletionItem {
	matches := p.shopwareConfig.Matching(ctx.Partial)
	typed := protocol.Range{Start: protocol.Position{Line: pos.Line, Character: pos.Character - len(ctx.Partial)}, End: pos}
	items := make([]protocol.CompletionItem, 0, len(matches))
	for _, field := range matches {
		detail := field.Type
		if field.Label != "" {
			detail += " · " + field.Label
		}
		items = append(items, protocol.CompletionItem{
			Label:    field.Key,
			Kind:     protocol.CompletionItemKindProperty,
			Detail:   detail,
			SortText: "0" + field.Key,
			TextEdit: &protocol.TextEdit{Range: typed, NewText: field.Key},
		})
	}
	return items
}
