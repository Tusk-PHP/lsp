package hover

import (
	frameworkdrupal "github.com/Tusk-PHP/lsp/internal/framework/drupal"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
)

// SetDrupalPlugins gives hover the plugins a Drupal project declares, so an
// id that names one shows its class.
func (p *Provider) SetDrupalPlugins(plugins *frameworkdrupal.Plugins) {
	p.drupalPlugins = plugins
}

// drupalPluginHover describes the class of the plugin the string at the
// cursor names; nil when it names none.
func (p *Provider) drupalPluginHover(r *resolve.Resolver, ctx *sourcectx.CursorContext) *protocol.Hover {
	name, ok := p.drupalPlugins.NameAt(r, p.index, ctx.File, ctx.Offset, p.container.ServiceArgument)
	if !ok {
		return nil
	}
	plugin, ok := p.drupalPlugins.Find(p.index, name.Type, name.ID)
	if !ok {
		return nil
	}
	class := p.index.Lookup(plugin.Class)
	if class == nil {
		return nil
	}
	return &protocol.Hover{Contents: protocol.MarkupContent{Kind: "markdown", Value: p.formatHover(class)}}
}
