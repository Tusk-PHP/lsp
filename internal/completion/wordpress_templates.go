package completion

import (
	frameworkwordpress "github.com/Tusk-PHP/lsp/internal/framework/wordpress"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

// SetWordPressThemes gives completion the templates of a WordPress project's
// themes, for the names get_template_part() and locate_template() take.
func (p *Provider) SetWordPressThemes(themes *frameworkwordpress.Themes) {
	p.wordpressThemes = themes
}

// completeWordPressTemplates offers the templates the string at the cursor may
// name, each replacing what is typed in it before the cursor at pos.
func (p *Provider) completeWordPressTemplates(uri string, arg frameworkwordpress.TemplateArg, pos protocol.Position) []protocol.CompletionItem {
	templates := p.wordpressThemes.Matching(uri, arg)
	typed := protocol.Range{Start: protocol.Position{Line: pos.Line, Character: pos.Character - len(arg.Partial())}, End: pos}
	items := make([]protocol.CompletionItem, 0, len(templates))
	for _, template := range templates {
		items = append(items, protocol.CompletionItem{
			Label:    template.Name,
			Kind:     protocol.CompletionItemKindFile,
			Detail:   template.File,
			SortText: "0" + template.Name,
			TextEdit: &protocol.TextEdit{Range: typed, NewText: template.Name},
		})
	}
	return items
}
