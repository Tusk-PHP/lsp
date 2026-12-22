package completion

import (
	"fmt"

	"github.com/Tusk-PHP/lsp/internal/framework/livewire"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

// SetLivewireViews gives completion what the `wire:` attributes of a
// Livewire view can name.
func (p *Provider) SetLivewireViews(views *livewire.Views) {
	p.livewireViews = views
}

// GetLivewireCompletions completes the `wire:` attributes and `$wire` of a
// Blade view, and the components it names with their attributes. ok is false
// where Livewire has nothing to say and Blade or PHP may answer.
func (p *Provider) GetLivewireCompletions(uri, source string, pos protocol.Position) (items []protocol.CompletionItem, ok bool) {
	found, ok := p.livewireViews.CompletionsAt(uri, source, pos)
	if !ok {
		return nil, false
	}
	return p.livewireItems(found), true
}

// completeLivewireNames completes the component a route is given:
// `Route::livewire('/settings', 'pages::settings')`.
func (p *Provider) completeLivewireNames(partial string, pos protocol.Position) []protocol.CompletionItem {
	start := protocol.Position{Line: pos.Line, Character: pos.Character - len(partial)}
	return p.livewireItems(livewire.Completions{Range: protocol.Range{Start: start, End: pos}, Items: p.livewireViews.ComponentItems(partial)})
}

// completeLivewireEvents completes the event a component dispatches or
// listens for in PHP: `$this->dispatch('saved')`, `#[On('saved')]`.
func (p *Provider) completeLivewireEvents(partial string, pos protocol.Position) []protocol.CompletionItem {
	start := protocol.Position{Line: pos.Line, Character: pos.Character - len(partial)}
	return p.livewireItems(livewire.Completions{Range: protocol.Range{Start: start, End: pos}, Items: p.livewireViews.EventItems()})
}

func (p *Provider) livewireItems(found livewire.Completions) []protocol.CompletionItem {
	items := make([]protocol.CompletionItem, 0, len(found.Items))
	for i, f := range found.Items {
		item := protocol.CompletionItem{
			Label:         f.Label,
			Kind:          protocol.CompletionItemKindProperty,
			Detail:        f.Detail,
			Documentation: f.Doc,
			FilterText:    f.Label,
			SortText:      fmt.Sprintf("%04d", i),
			TextEdit:      &protocol.TextEdit{Range: found.Range, NewText: f.Insert},
		}
		if f.Class {
			item.Kind = protocol.CompletionItemKindClass
		}
		if f.Event {
			item.Kind = protocol.CompletionItemKindEvent
		}
		if f.Symbol != nil {
			item.Kind = symKind(f.Symbol.Kind)
			p.describeMember(&item, f.Symbol)
		}
		if f.Snippet {
			item.InsertTextFormat = 2
		}
		items = append(items, item)
	}
	return sanitizeCompletions(items)
}
