package hover

import (
	frameworklaravel "github.com/Tusk-PHP/lsp/internal/framework/laravel"
	"github.com/Tusk-PHP/lsp/internal/framework/livewire"
	"github.com/Tusk-PHP/lsp/internal/indexing"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
)

// SetLivewireViews gives hover what the `wire:` attributes of a Livewire
// view refer to.
func (p *Provider) SetLivewireViews(views *livewire.Views) {
	p.livewireViews = views
}

// GetLivewireHover answers hover on a `wire:` attribute's name, on the
// methods and properties its value or `$wire` names, and on another component
// a view names and what its tag passes it, and on an event in a view or a PHP
// file. ok is false anywhere else.
func (p *Provider) GetLivewireHover(uri, source string, pos protocol.Position) (*protocol.Hover, bool) {
	if event, ok := p.livewireViews.EventAt(uri, source, pos); ok {
		return p.livewireTargetHover(livewire.Target{Range: event.Range, Doc: event.Doc}), true
	}
	if !indexing.IsBlade(uri) {
		return nil, false
	}
	target, ok := p.livewireViews.TargetAt(uri, source, pos)
	if !ok {
		return nil, false
	}
	return p.livewireTargetHover(target), true
}

// livewireNameHover describes the component a route is given, or is nil when
// the cursor isn't on one.
func (p *Provider) livewireNameHover(ctx *sourcectx.CursorContext) *protocol.Hover {
	arg, ok := ctx.CallArg()
	if !ok || p.framework != "laravel" || !frameworklaravel.IsLivewireNameArg(arg) {
		return nil
	}
	target, ok := p.livewireViews.ComponentTarget(arg.Text)
	if !ok {
		return nil
	}
	h := p.livewireTargetHover(target)
	h.Range = nil
	return h
}

func (p *Provider) livewireTargetHover(target livewire.Target) *protocol.Hover {
	text := target.Doc
	if target.Symbol != nil {
		text = p.formatHover(target.Symbol)
	}
	return &protocol.Hover{Contents: protocol.MarkupContent{Kind: "markdown", Value: text}, Range: &target.Range}
}
