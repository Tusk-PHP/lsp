package completion

import (
	"strings"

	frameworklaravel "github.com/Tusk-PHP/lsp/internal/framework/laravel"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

func (p *Provider) completeLaravelViews(ctx *frameworklaravel.ViewContext) []protocol.CompletionItem {
	matches := p.views.Search(ctx.Partial)
	items := make([]protocol.CompletionItem, 0, len(matches))
	for _, view := range matches {
		insertText := view.Name
		if strings.HasPrefix(view.Name, ctx.Partial) {
			insertText = view.Name[len(ctx.Partial):]
		}
		items = append(items, protocol.CompletionItem{
			Label:      view.Name,
			Kind:       protocol.CompletionItemKindModule,
			Detail:     "Laravel view",
			InsertText: insertText,
			FilterText: view.Name,
			SortText:   "0" + view.Name,
		})
	}
	return items
}
