package completion

import (
	frameworkdrupal "github.com/Tusk-PHP/lsp/internal/framework/drupal"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

// SetDrupalPlugins gives completion the plugins a Drupal project declares,
// for the ids a plugin manager and a render array's '#type' take.
func (p *Provider) SetDrupalPlugins(plugins *frameworkdrupal.Plugins) {
	p.drupalPlugins = plugins
}

// completeDrupalPlugins offers the ids of the plugins name's type has that
// start with what is typed before the cursor at pos, each replacing that
// text.
func (p *Provider) completeDrupalPlugins(name frameworkdrupal.PluginName, uri string, pos protocol.Position) []protocol.CompletionItem {
	plugins := p.drupalPlugins.StartingWith(p.index, name.Type, name.Partial, uri)
	typed := protocol.Range{Start: protocol.Position{Line: pos.Line, Character: pos.Character - len(name.Partial)}, End: pos}
	items := make([]protocol.CompletionItem, 0, len(plugins))
	for _, plugin := range plugins {
		item := protocol.CompletionItem{
			Label:    plugin.ID,
			Kind:     protocol.CompletionItemKindClass,
			Detail:   plugin.Class,
			SortText: "0" + plugin.ID,
			TextEdit: &protocol.TextEdit{Range: typed, NewText: plugin.ID},
		}
		if class := p.index.Lookup(plugin.Class); class != nil {
			item.Documentation = parser.ParseDocBlock(class.DocComment).Summary
		}
		items = append(items, item)
	}
	return items
}
