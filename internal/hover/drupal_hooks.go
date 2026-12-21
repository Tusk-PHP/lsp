package hover

import (
	"strings"

	frameworkdrupal "github.com/Tusk-PHP/lsp/internal/framework/drupal"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
)

// SetDrupalHooks gives hover the hooks a Drupal site documents, so a hook
// implementation and a hook's name show the hook's documentation.
func (p *Provider) SetDrupalHooks(hooks *frameworkdrupal.Hooks) {
	p.drupalHooks = hooks
}

// drupalHookNameHover describes the hook a string names, in #[Hook('…')] or
// a module handler's invokeAll(), invoke() or alter(), with its
// hook_<name>() documentation; nil when the cursor isn't on one.
func (p *Provider) drupalHookNameHover(r *resolve.Resolver, ctx *sourcectx.CursorContext) *protocol.Hover {
	if p.drupalHooks == nil {
		return nil
	}
	arg, ok := ctx.CallArg()
	if !ok {
		if arg, ok = ctx.AttributeArg(); !ok {
			return nil
		}
	}
	file := ctx.File
	hook, ok := frameworkdrupal.HookNameArg(p.index, arg,
		func(name string) string { return r.ResolveClassName(name, file) },
		func(e ast.Expr) string { return resolve.PlainTypeName(r.NodeType(file, e)) })
	if !ok {
		return nil
	}
	decl, ok := p.drupalHooks.Declaration(hook.Name)
	if !ok {
		return nil
	}
	fn := p.index.Lookup(decl.Function)
	if fn == nil {
		return nil
	}
	return &protocol.Hover{Contents: protocol.MarkupContent{Kind: "markdown", Value: p.formatHover(fn)}}
}

// drupalHookDoc is what hover adds to the card of a function or method that
// implements a Drupal hook: the hook it implements and that hook's
// documentation from its hook_<name>() function. It is "" for anything else.
func (p *Provider) drupalHookDoc(sym *symbols.Symbol) string {
	if p.drupalHooks == nil || sym == nil || sym.Kind != symbols.KindFunction && sym.Kind != symbols.KindMethod {
		return ""
	}
	_, decl, ok := p.drupalHooks.ImplementationAt(sym.URI, sym.FQN)
	if !ok {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("\n---\n\nImplements `" + decl.Function + "()`\n")
	if fn := p.index.Lookup(decl.Function); fn != nil {
		doc := p.getEffectiveDocBlock(fn)
		if doc.Summary != "" {
			sb.WriteString("\n" + doc.Summary + "\n")
		}
		sb.WriteString(p.formatDocBlockDetails(doc))
	}
	return sb.String()
}
