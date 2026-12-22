package analyzer

import (
	frameworkdrupal "github.com/Tusk-PHP/lsp/internal/framework/drupal"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
)

// SetDrupalPlugins gives definition the plugins a Drupal project declares,
// for the ids that name them.
func (a *Analyzer) SetDrupalPlugins(plugins *frameworkdrupal.Plugins) {
	a.drupalPlugins = plugins
}

// drupalPluginDefinition is the class of the plugin the string at the
// cursor names, or nil.
func (a *Analyzer) drupalPluginDefinition(r *resolve.Resolver, ctx *sourcectx.CursorContext) *protocol.Location {
	name, ok := a.drupalPlugins.NameAt(r, a.index, ctx.File, ctx.Offset, a.container.ServiceArgument)
	if !ok {
		return nil
	}
	plugin, ok := a.drupalPlugins.Find(a.index, name.Type, name.ID)
	if !ok {
		return nil
	}
	return symbolLocation(a.index.Lookup(plugin.Class))
}
