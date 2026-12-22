package completion

import (
	"fmt"

	frameworksymfony "github.com/Tusk-PHP/lsp/internal/framework/symfony"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

// SetTwigTypes gives completion what a Symfony project's Twig templates can
// read.
func (p *Provider) SetTwigTypes(types *frameworksymfony.TwigTypes) {
	p.twigTypes = types
}

// GetTwigCompletions answers completion in a Twig template: the variables it
// can read, or the members of the one before the cursor.
func (p *Provider) GetTwigCompletions(uri, source string, pos protocol.Position) []protocol.CompletionItem {
	found, ok := p.twigTypes.CompletionsAt(p.engine.Resolver(), uri, source, pos)
	if !ok {
		return nil
	}
	items := make([]protocol.CompletionItem, 0, len(found.Items))
	for i, v := range found.Items {
		item := protocol.CompletionItem{
			Label:    v.Name,
			SortText: fmt.Sprintf("%04d", i),
			TextEdit: &protocol.TextEdit{Range: found.Range, NewText: v.Name},
		}
		if v.Symbol == nil {
			item.Kind, item.Detail = protocol.CompletionItemKindVariable, v.Type.FullString()
		} else {
			item.Kind = symKind(v.Symbol.Kind)
			p.describeMember(&item, v.Symbol)
		}
		if v.Call {
			item.InsertTextFormat = 2 // a snippet
			item.TextEdit.NewText += "($0)"
		}
		items = append(items, item)
	}
	return sanitizeCompletions(items)
}
