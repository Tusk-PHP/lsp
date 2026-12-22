package completion

import (
	"strings"

	frameworkshopware "github.com/Tusk-PHP/lsp/internal/framework/shopware"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

// completeShopwareFields offers the DAL fields and associations, or the
// entities, that can follow what is typed of path before the cursor at pos,
// each replacing the segment being typed.
func completeShopwareFields(entities *frameworkshopware.Entities, path frameworkshopware.FieldPath, pos protocol.Position) []protocol.CompletionItem {
	segment := path.Typed()
	if strings.ContainsAny(segment, "\r\n") {
		return nil // it starts on an earlier line
	}
	typed := protocol.Range{Start: protocol.Position{Line: pos.Line, Character: pos.Character - len(segment)}, End: pos}
	fields, named := path.Candidates()
	items := make([]protocol.CompletionItem, 0, len(fields)+len(named))
	add := func(name, detail string, kind protocol.CompletionItemKind) {
		items = append(items, protocol.CompletionItem{
			Label:    name,
			Kind:     kind,
			Detail:   detail,
			SortText: "0" + name,
			TextEdit: &protocol.TextEdit{Range: typed, NewText: name},
		})
	}
	for _, f := range fields {
		if !f.Association {
			add(f.Name, f.Type, protocol.CompletionItemKindProperty)
			continue
		}
		detail := f.Type
		if target, ok := entities.Target(f); ok {
			detail += " → " + target.Name
		}
		add(f.Name, detail, protocol.CompletionItemKindReference)
	}
	for _, e := range named {
		add(e.Name, e.Definition, protocol.CompletionItemKindModule)
	}
	return items
}
