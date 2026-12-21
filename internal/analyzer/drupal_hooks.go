package analyzer

import (
	frameworkdrupal "github.com/Tusk-PHP/lsp/internal/framework/drupal"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
)

// SetDrupalHooks gives definition, references and implementation the hooks
// a Drupal site documents and their implementations.
func (a *Analyzer) SetDrupalHooks(hooks *frameworkdrupal.Hooks) {
	a.drupalHooks = hooks
}

// drupalHookAt is the documented hook the cursor names: the hook a string
// names in #[Hook('…')] or a module handler's invokeAll(), invoke() or
// alter(), or, on the name in its declaration, the hook a function or method
// implements.
func (a *Analyzer) drupalHookAt(r *resolve.Resolver, ctx *sourcectx.CursorContext) (frameworkdrupal.HookDeclaration, bool) {
	if a.drupalHooks == nil {
		return frameworkdrupal.HookDeclaration{}, false
	}
	if ctx.Declared {
		_, decl, ok := a.drupalHooks.ImplementationAt(ctx.URI, declaredFQN(ctx))
		return decl, ok
	}
	arg, ok := ctx.CallArg()
	if !ok {
		if arg, ok = ctx.AttributeArg(); !ok {
			return frameworkdrupal.HookDeclaration{}, false
		}
	}
	file := ctx.File
	hook, ok := frameworkdrupal.HookNameArg(a.index, arg,
		func(name string) string { return r.ResolveClassName(name, file) },
		func(e ast.Expr) string { return resolve.PlainTypeName(r.NodeType(file, e)) })
	if !ok {
		return frameworkdrupal.HookDeclaration{}, false
	}
	return a.drupalHooks.Declaration(hook.Name)
}

// declaredFQN is the fully qualified name of the function or member whose
// declaration the cursor is on.
func declaredFQN(ctx *sourcectx.CursorContext) string {
	switch {
	case ctx.EnclosingFQN != "":
		return ctx.EnclosingFQN + "::" + ctx.SymbolText
	case ctx.File != nil && ctx.File.Namespace != "":
		return ctx.File.Namespace + `\` + ctx.SymbolText
	}
	return ctx.SymbolText
}

// drupalHookDefinition is the hook_<name>() function that documents the hook
// the cursor names (see drupalHookAt), or nil.
func (a *Analyzer) drupalHookDefinition(r *resolve.Resolver, ctx *sourcectx.CursorContext) *protocol.Location {
	decl, ok := a.drupalHookAt(r, ctx)
	if !ok {
		return nil
	}
	return &protocol.Location{URI: decl.URI, Range: decl.Range}
}

// drupalHookNameImplementations are the implementations of the hook a
// string names in #[Hook('…')], invokeAll(), invoke() or alter(), or nil.
func (a *Analyzer) drupalHookNameImplementations(r *resolve.Resolver, ctx *sourcectx.CursorContext) []protocol.Location {
	if ctx.Declared {
		return nil
	}
	decl, ok := a.drupalHookAt(r, ctx)
	if !ok {
		return nil
	}
	return a.implementationLocations(decl)
}

// drupalHookImplementations are the functions and methods that implement
// the hook a hook_<name>() function documents.
func (a *Analyzer) drupalHookImplementations(sym *symbols.Symbol) []protocol.Location {
	decl, ok := a.drupalHooks.DeclaredBy(sym)
	if !ok {
		return nil
	}
	return a.implementationLocations(decl)
}

func (a *Analyzer) implementationLocations(decl frameworkdrupal.HookDeclaration) []protocol.Location {
	impls := a.drupalHooks.Implementations(decl)
	locs := make([]protocol.Location, len(impls))
	for i, impl := range impls {
		locs[i] = protocol.Location{URI: impl.URI, Range: impl.Range}
	}
	return locs
}
