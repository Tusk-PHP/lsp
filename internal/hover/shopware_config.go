package hover

import (
	"path"
	"strings"

	frameworkshopware "github.com/Tusk-PHP/lsp/internal/framework/shopware"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/parser/ast"
)

// SetShopwareConfig sets the settings a Shopware project's config.xml files
// declare, described on the key SystemConfigService takes.
func (p *Provider) SetShopwareConfig(keys *frameworkshopware.ConfigKeys) {
	p.shopwareConfig = keys
}

// shopwareConfigHover describes the setting whose key the cursor at pos is
// on, over the key's text: its type, label and default. It is nil when the
// cursor isn't on a key a config.xml declares.
func (p *Provider) shopwareConfigHover(r *resolve.Resolver, ctx *sourcectx.CursorContext, pos protocol.Position) *protocol.Hover {
	if p.shopwareConfig == nil {
		return nil
	}
	arg, ok := ctx.CallArg()
	if !ok {
		return nil
	}
	file := ctx.File
	keyCtx, ok := frameworkshopware.ConfigKeyArg(p.index, arg, func(e ast.Expr) string { return resolve.PlainTypeName(r.NodeType(file, e)) })
	if !ok {
		return nil
	}
	field := p.shopwareConfig.Find(keyCtx.Key)
	if field == nil {
		return nil
	}
	var b strings.Builder
	kind := "input-field"
	if field.Component {
		kind = "component"
	}
	b.WriteString("```php\n(setting) " + field.Key + "\n```\n\n")
	b.WriteString("`" + field.Type + "` " + kind)
	if field.Label != "" {
		b.WriteString(": " + field.Label)
	}
	if field.Default != "" {
		b.WriteString("\n\nDefault: `" + field.Default + "`")
	}
	b.WriteString("\n\nDeclared in `" + path.Base(field.URI) + "`")
	start := protocol.Position{Line: pos.Line, Character: pos.Character - len(keyCtx.Partial)}
	key := protocol.Range{Start: start, End: protocol.Position{Line: pos.Line, Character: start.Character + len(keyCtx.Key)}}
	h := markdownHover(b.String())
	h.Range = &key
	return h
}
