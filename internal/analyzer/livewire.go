package analyzer

import (
	"github.com/Tusk-PHP/lsp/internal/framework/livewire"
	"github.com/Tusk-PHP/lsp/internal/indexing"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
)

// SetLivewireViews gives go-to-definition and signature help what the
// `wire:` attributes of a Livewire view refer to.
func (a *Analyzer) SetLivewireViews(views *livewire.Views) {
	a.livewireViews = views
}

// FindLivewireDefinition answers go-to-definition on a method or property a
// `wire:` attribute or `$wire` names, and on another component a view names
// and what its tag passes it. On an event, in a view or a PHP file, it goes
// from a dispatch to the listeners it reaches and from a listener to the
// dispatches it hears. ok is false when pos isn't on one of Livewire's names;
// a name Livewire itself provides has no definition.
func (a *Analyzer) FindLivewireDefinition(uri, source string, pos protocol.Position) (locs []protocol.Location, ok bool) {
	if event, ok := a.livewireViews.EventAt(uri, source, pos); ok {
		return livewireLocations(event.Definitions), true
	}
	if !indexing.IsBlade(uri) {
		return nil, false
	}
	target, ok := a.livewireViews.TargetAt(uri, source, pos)
	if !ok {
		return nil, false
	}
	if target.Declared != nil {
		return []protocol.Location{{URI: target.Declared.URI, Range: target.Declared.Range}}, true
	}
	if loc := symbolLocation(target.Symbol); loc != nil {
		locs = append(locs, *loc)
	}
	return locs, true
}

// FindLivewireReferences returns the places that name the event at pos, in
// PHP and in views; its listeners count as its declarations. ok is false when
// pos isn't on an event.
func (a *Analyzer) FindLivewireReferences(uri, source string, pos protocol.Position, declarations bool) (locs []protocol.Location, ok bool) {
	event, ok := a.livewireViews.EventAt(uri, source, pos)
	if !ok {
		return nil, false
	}
	locs = livewireLocations(event.Dispatches)
	if declarations {
		locs = append(locs, livewireLocations(event.Listeners)...)
	}
	return locs, true
}

func livewireLocations(places []livewire.Location) []protocol.Location {
	locs := make([]protocol.Location, len(places))
	for i, p := range places {
		locs[i] = protocol.Location{URI: p.URI, Range: p.Range}
	}
	return locs
}

// livewireNameDefinition is where the component with this name is, or nil.
func (a *Analyzer) livewireNameDefinition(name string) *protocol.Location {
	target, ok := a.livewireViews.ComponentTarget(name)
	if !ok {
		return nil
	}
	return &protocol.Location{URI: target.Declared.URI, Range: target.Declared.Range}
}

// GetLivewireSignatureHelp answers signature help inside the arguments a
// view passes to a method of its component.
func (a *Analyzer) GetLivewireSignatureHelp(uri, source string, pos protocol.Position) (*protocol.SignatureHelp, bool) {
	method, argument, ok := a.livewireViews.CallAt(uri, source, pos)
	if !ok {
		return nil, false
	}
	active := activeParameter(method.Params, sourcectx.Call{Argument: argument})
	return signatureHelp(method.Name+formatParamLabel(method), method.Params, active), true
}
