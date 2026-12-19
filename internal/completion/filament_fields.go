package completion

import (
	frameworklaravel "github.com/Tusk-PHP/lsp/internal/framework/laravel"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/ast"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
)

// completeFilamentFields offers the names of the form fields made in the
// file to the path typed in `$get('…')` or `$set('…')`, after any ../ steps.
func (p *Provider) completeFilamentFields(r *resolve.Resolver, uri, source string, file *parser.FileNode, arg ast.CallArg, pos protocol.Position) []protocol.CompletionItem {
	tree, _ := sourcectx.IndexedTree(p.index, uri, source)
	_, typed := frameworklaravel.SplitFilamentPath(arg.Partial)
	edit := protocol.Range{Start: protocol.Position{Line: pos.Line, Character: pos.Character - len(typed)}, End: pos}
	seen := map[string]bool{}
	var items []protocol.CompletionItem
	for i, field := range frameworklaravel.FilamentFields(r, p.index, file, tree) {
		if seen[field.Name] || !hasPrefixFold(field.Name, typed) {
			continue
		}
		seen[field.Name] = true
		items = append(items, protocol.CompletionItem{
			Label:    field.Name,
			Kind:     protocol.CompletionItemKindField,
			Detail:   shortClassName(field.Class),
			SortText: sortRank(i) + field.Name,
			TextEdit: &protocol.TextEdit{Range: edit, NewText: field.Name},
		})
	}
	return items
}
