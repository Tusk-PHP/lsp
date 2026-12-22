package hover

import (
	"github.com/Tusk-PHP/lsp/internal/framework/livewire"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

// SetLivewireViews gives hover what the `wire:` attributes of a Livewire
// view refer to.
func (p *Provider) SetLivewireViews(views *livewire.Views) {
	p.livewireViews = views
}

// GetLivewireHover answers hover on a `wire:` attribute's name, and on the
// methods and properties its value or `$wire` names. ok is false anywhere
// else.
func (p *Provider) GetLivewireHover(uri, source string, pos protocol.Position) (*protocol.Hover, bool) {
	target, ok := p.livewireViews.TargetAt(uri, source, pos)
	if !ok {
		return nil, false
	}
	text := target.Doc
	if target.Symbol != nil {
		text = p.formatHover(target.Symbol)
	}
	return &protocol.Hover{Contents: protocol.MarkupContent{Kind: "markdown", Value: text}, Range: &target.Range}, true
}
