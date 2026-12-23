package analyzer

import (
	frameworkwordpress "github.com/Tusk-PHP/lsp/internal/framework/wordpress"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
)

// SetWordPressHooks gives definition and references the calls that name a
// WordPress project's hooks.
func (a *Analyzer) SetWordPressHooks(hooks *frameworkwordpress.Hooks) {
	a.wordpressHooks = hooks
}

// wordpressHookAt is the name of the hook the cursor is on in add_action(),
// apply_filters() and the like.
func (a *Analyzer) wordpressHookAt(ctx *sourcectx.CursorContext) (string, bool) {
	if a.wordpressHooks == nil || ctx == nil {
		return "", false
	}
	arg, _ := ctx.CallArg()
	name, ok := a.wordpressHooks.NameArg(arg)
	return name.Name, ok
}

// wordpressHookDefinition is the call that fires the hook the cursor names,
// or nil.
func (a *Analyzer) wordpressHookDefinition(ctx *sourcectx.CursorContext) *protocol.Location {
	name, _ := a.wordpressHookAt(ctx)
	call, ok := a.wordpressHooks.Fired(name)
	if !ok {
		return nil
	}
	return &protocol.Location{URI: call.URI, Range: call.Range}
}

// wordpressHookReferences are the calls that name the hook the cursor names.
// ok is false when the cursor isn't on a hook's name.
func (a *Analyzer) wordpressHookReferences(ctx *sourcectx.CursorContext) (refs References, ok bool) {
	name, ok := a.wordpressHookAt(ctx)
	if !ok {
		return References{}, false
	}
	for _, call := range a.wordpressHooks.Calls(name) {
		refs.Locations = append(refs.Locations, protocol.Location{URI: call.URI, Range: call.Range})
	}
	return refs, true
}
