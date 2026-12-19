package analyzer

import (
	frameworklaravel "github.com/Tusk-PHP/lsp/internal/framework/laravel"
	"github.com/Tusk-PHP/lsp/internal/php/ast"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
)

// filamentFieldDefinition goes from the path in `$get('hours')` or
// `$set('hours', …)` to the field made with `make('hours')` in the same
// file, the first one when several share the name.
func (a *Analyzer) filamentFieldDefinition(r *resolve.Resolver, uri, source string, ctx *sourcectx.CursorContext) *protocol.Location {
	if a.framework != "laravel" {
		return nil
	}
	arg, ok := ctx.CallArg()
	if !ok || !frameworklaravel.FilamentFieldArg(r, ctx.File, arg) {
		return nil
	}
	_, name := frameworklaravel.SplitFilamentPath(arg.Text)
	if name == "" {
		return nil
	}
	tree, _ := sourcectx.IndexedTree(a.index, uri, source)
	for _, field := range frameworklaravel.FilamentFields(r, a.index, ctx.File, tree) {
		if field.Name != name {
			continue
		}
		lines := ast.NewLines(source)
		startLine, startCol := lines.Position(field.At.Start)
		endLine, endCol := lines.Position(field.At.End)
		return &protocol.Location{URI: uri, Range: protocol.Range{
			Start: protocol.Position{Line: startLine, Character: startCol},
			End:   protocol.Position{Line: endLine, Character: endCol},
		}}
	}
	return nil
}
