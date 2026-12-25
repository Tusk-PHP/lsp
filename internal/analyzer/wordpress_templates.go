package analyzer

import (
	frameworkwordpress "github.com/Tusk-PHP/lsp/internal/framework/wordpress"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
)

// SetWordPressThemes gives definition the templates of a WordPress project's
// themes.
func (a *Analyzer) SetWordPressThemes(themes *frameworkwordpress.Themes) {
	a.wordpressThemes = themes
}

// wordpressTemplateDefinition is the file WordPress loads for the template the
// cursor names in get_template_part() or locate_template(), or nil.
func (a *Analyzer) wordpressTemplateDefinition(ctx *sourcectx.CursorContext) *protocol.Location {
	arg, _ := ctx.CallArg()
	template, ok := a.wordpressThemes.TemplateArg(arg)
	if !ok {
		return nil
	}
	uri, ok := a.wordpressThemes.Find(ctx.URI, template)
	if !ok {
		return nil
	}
	return &protocol.Location{URI: uri}
}
