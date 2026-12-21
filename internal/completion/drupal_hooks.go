package completion

import (
	"strings"

	frameworkdrupal "github.com/Tusk-PHP/lsp/internal/framework/drupal"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/parser/ast"
)

// SetDrupalHooks gives completion the hooks a Drupal site documents, for
// the hook names of #[Hook('…')] and a module handler's invokeAll(),
// invoke() and alter().
func (p *Provider) SetDrupalHooks(hooks *frameworkdrupal.Hooks) {
	p.drupalHooks = hooks
}

// drupalHookArg reads the string argument at the cursor that names a hook.
func (p *Provider) drupalHookArg(r *resolve.Resolver, ctx *sourcectx.CursorContext) (frameworkdrupal.HookArg, bool) {
	if p.drupalHooks == nil {
		return frameworkdrupal.HookArg{}, false
	}
	arg, ok := ctx.CallArg()
	if !ok {
		if arg, ok = ctx.AttributeArg(); !ok {
			return frameworkdrupal.HookArg{}, false
		}
	}
	file := ctx.File
	return frameworkdrupal.HookNameArg(p.index, arg,
		func(name string) string { return r.ResolveClassName(name, file) },
		func(e ast.Expr) string { return resolve.PlainTypeName(r.NodeType(file, e)) })
}

// completeDrupalHooks offers the documented hooks' names starting with the
// argument's partial text: their names after hook_, or for an alter type
// the alter hooks' names without _alter. A name with placeholders, such as
// form_FORM_ID_alter, is offered as written, for the placeholders to be
// replaced.
func (p *Provider) completeDrupalHooks(hook frameworkdrupal.HookArg) []protocol.CompletionItem {
	partial := strings.ToLower(hook.Partial) // not a PHP name
	wrap := "'"
	if hook.Quote == `"` {
		wrap = `"`
	}
	var items []protocol.CompletionItem
	for _, decl := range p.drupalHooks.Declarations() {
		name := decl.Name
		if hook.Alter {
			var ok bool
			if name, ok = strings.CutSuffix(name, "_alter"); !ok || name == "" {
				continue
			}
		}
		if partial != "" && !strings.HasPrefix(strings.ToLower(name), partial) { // not a PHP name
			continue
		}
		insert := name
		if hook.Quote == "" {
			insert = wrap + name + wrap
		}
		item := protocol.CompletionItem{
			Label:      name,
			Kind:       protocol.CompletionItemKindEvent,
			Detail:     decl.Function + "()",
			InsertText: insert,
			SortText:   "0" + name,
		}
		if fn := p.index.Lookup(decl.Function); fn != nil {
			if summary := parser.ParseDocBlock(fn.DocComment).Summary; summary != "" {
				item.Documentation = summary
			}
		}
		items = append(items, item)
	}
	return items
}
