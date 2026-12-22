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
// Blade view. ok is false where Livewire has nothing to say and Blade or PHP
// may answer.
func (p *Provider) GetLivewireCompletions(uri, source string, pos protocol.Position) (items []protocol.CompletionItem, ok bool) {
	found, ok := p.livewireViews.CompletionsAt(uri, source, pos)
	if !ok {
		return nil, false
	}
	items = make([]protocol.CompletionItem, 0, len(found.Items))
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
		if f.Symbol != nil {
			item.Kind = symKind(f.Symbol.Kind)
			p.describeMember(&item, f.Symbol)
		}
		if f.Snippet {
			item.InsertTextFormat = 2
		}
		items = append(items, item)
	}
	return sanitizeCompletions(items), true
}
