package completion

import (
	frameworkdrupal "github.com/Tusk-PHP/lsp/internal/framework/drupal"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

// SetDrupalRoutes gives completion the routes a Drupal project declares, for
// the names PHP and YAML refer to them by.
func (p *Provider) SetDrupalRoutes(routes *frameworkdrupal.Routes) {
	p.drupalRoutes = routes
}

// completeDrupalRoutes offers the routes whose names start with partial, what
// is typed before the cursor at pos, each replacing that text.
func (p *Provider) completeDrupalRoutes(partial, uri string, pos protocol.Position) []protocol.CompletionItem {
	routes := p.drupalRoutes.StartingWith(p.index, partial, uri)
	typed := protocol.Range{Start: protocol.Position{Line: pos.Line, Character: pos.Character - len(partial)}, End: pos}
	items := make([]protocol.CompletionItem, 0, len(routes))
	for _, route := range routes {
		items = append(items, protocol.CompletionItem{
			Label:    route.Name,
			Kind:     protocol.CompletionItemKindValue,
			Detail:   route.Path,
			SortText: "0" + route.Name,
			TextEdit: &protocol.TextEdit{Range: typed, NewText: route.Name},
		})
	}
	return items
}
