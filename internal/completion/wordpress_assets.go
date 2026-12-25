package completion

import (
	frameworkwordpress "github.com/Tusk-PHP/lsp/internal/framework/wordpress"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

// SetWordPressAssets gives completion the scripts and styles a WordPress
// project registers, for the handles wp_enqueue_script() and the like take.
func (p *Provider) SetWordPressAssets(assets *frameworkwordpress.Assets) {
	p.wordpressAssets = assets
}

// completeWordPressAssets offers the handles the string at the cursor may
// name, each replacing what is typed in it before the cursor at pos.
func (p *Provider) completeWordPressAssets(arg frameworkwordpress.AssetArg, pos protocol.Position) []protocol.CompletionItem {
	handles := p.wordpressAssets.StartingWith(arg)
	typed := protocol.Range{Start: protocol.Position{Line: pos.Line, Character: pos.Character - len(arg.Partial)}, End: pos}
	items := make([]protocol.CompletionItem, 0, len(handles))
	for _, handle := range handles {
		items = append(items, protocol.CompletionItem{
			Label:    handle,
			Kind:     protocol.CompletionItemKindValue,
			Detail:   string(arg.Kind),
			SortText: "0" + handle,
			TextEdit: &protocol.TextEdit{Range: typed, NewText: handle},
		})
	}
	return items
}
