package hover

import (
	"strings"

	frameworkwordpress "github.com/Tusk-PHP/lsp/internal/framework/wordpress"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
)

// SetWordPressHooks gives hover the hooks a WordPress project fires, so a
// hook's name shows the documentation of the call that fires it.
func (p *Provider) SetWordPressHooks(hooks *frameworkwordpress.Hooks) {
	p.wordpressHooks = hooks
}

// wordpressHookHover describes the hook a string names in add_action(),
// apply_filters() and the like: the call that fires it and the docblock above
// that call. It is nil when the cursor isn't on the name of a hook that
// something fires.
func (p *Provider) wordpressHookHover(ctx *sourcectx.CursorContext) *protocol.Hover {
	if p.wordpressHooks == nil {
		return nil
	}
	arg, _ := ctx.CallArg()
	name, ok := p.wordpressHooks.NameArg(arg)
	if !ok {
		return nil
	}
	call, ok := p.wordpressHooks.Fired(name.Name)
	if !ok {
		return nil
	}
	source := p.index.GetFileSource(call.URI)
	text := call.Text(source)
	if text == "" {
		return nil
	}
	var sb strings.Builder
	sb.WriteString("```php\n" + text + "\n```\n")
	doc := parser.ParseDocBlock(call.Doc(source))
	if doc.Summary != "" {
		sb.WriteString("\n" + doc.Summary + "\n")
	}
	sb.WriteString(p.formatDocBlockDetails(doc))
	return &protocol.Hover{Contents: protocol.MarkupContent{Kind: "markdown", Value: sb.String()}}
}
