package completion

import (
	"github.com/Tusk-PHP/lsp/internal/php/ast"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

// completeSymfonyFormOptions offers the options form type formType accepts
// whose name starts with what is typed of the key at pos. A key typed
// without quotes yet gets them.
func (p *Provider) completeSymfonyFormOptions(formType string, arg ast.CallArg, pos protocol.Position) []protocol.CompletionItem {
	options := p.symfonyForms.Options(formType)
	typed := protocol.Range{Start: protocol.Position{Line: pos.Line, Character: pos.Character - len(arg.Partial)}, End: pos}
	items := make([]protocol.CompletionItem, 0, len(options))
	for i, option := range options {
		if !hasPrefixFold(option.Name, arg.Partial) {
			continue
		}
		text := option.Name
		if arg.Value == ast.ArgEmpty {
			text = "'" + option.Name + "' => "
		}
		items = append(items, protocol.CompletionItem{
			Label:    option.Name,
			Kind:     protocol.CompletionItemKindProperty,
			Detail:   shortClassName(option.Class) + " option",
			SortText: sortRank(i) + option.Name,
			TextEdit: &protocol.TextEdit{Range: typed, NewText: text},
		})
	}
	return items
}

// sortRank keeps a type's own options before its parents'.
func sortRank(i int) string {
	const digits = "0123456789"
	return string([]byte{digits[i/1000%10], digits[i/100%10], digits[i/10%10], digits[i%10]})
}
