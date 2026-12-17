package completion

import (
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

// completeSymfonyTemplates offers the Twig templates whose name starts with
// what is typed before the cursor at pos, each replacing that text.
func (p *Provider) completeSymfonyTemplates(partial string, pos protocol.Position) []protocol.CompletionItem {
	matches := p.symfonyTemplates.Matching(partial)
	typed := protocol.Range{Start: protocol.Position{Line: pos.Line, Character: pos.Character - len(partial)}, End: pos}
	items := make([]protocol.CompletionItem, 0, len(matches))
	for _, template := range matches {
		items = append(items, protocol.CompletionItem{
			Label:    template.Name,
			Kind:     protocol.CompletionItemKindFile,
			Detail:   "Twig template",
			SortText: "0" + template.Name,
			TextEdit: &protocol.TextEdit{Range: typed, NewText: template.Name},
		})
	}
	return items
}
