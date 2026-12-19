package completion

import (
	"strings"

	frameworksymfony "github.com/Tusk-PHP/lsp/internal/framework/symfony"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

func (p *Provider) completeSymfonyRouteNames(partial, quote string) []protocol.CompletionItem {
	var items []protocol.CompletionItem
	lowerPartial := strings.ToLower(partial) // not a PHP name
	wrap := "'"
	if quote == `"` {
		wrap = `"`
	}

	for _, route := range frameworksymfony.DiscoverRoutes(p.index, p.symfonyBundles) {
		if lowerPartial != "" && !strings.HasPrefix(strings.ToLower(route.Name), lowerPartial) { // not a PHP name
			continue
		}

		insertText := route.Name
		if quote == "" {
			insertText = wrap + route.Name + wrap
		}

		detail := route.Path
		if detail == "" {
			detail = route.URI
		}

		items = append(items, protocol.CompletionItem{
			Label:      route.Name,
			Kind:       protocol.CompletionItemKindValue,
			Detail:     detail,
			InsertText: insertText,
			SortText:   "0" + route.Name,
		})
	}

	return items
}

// completeSymfonyCommandNames offers the project's console command names
// starting with partial.
func (p *Provider) completeSymfonyCommandNames(partial, quote string) []protocol.CompletionItem {
	var items []protocol.CompletionItem
	lowerPartial := strings.ToLower(partial) // not a PHP name
	wrap := "'"
	if quote == `"` {
		wrap = `"`
	}
	for _, cmd := range p.symfonyCommands.All() {
		if lowerPartial != "" && !strings.HasPrefix(strings.ToLower(cmd.Name), lowerPartial) { // not a PHP name
			continue
		}
		insertText := cmd.Name
		if quote == "" {
			insertText = wrap + cmd.Name + wrap
		}
		detail := cmd.Description
		if detail == "" {
			detail = cmd.ClassFQN
		}
		items = append(items, protocol.CompletionItem{
			Label:      cmd.Name,
			Kind:       protocol.CompletionItemKindValue,
			Detail:     detail,
			InsertText: insertText,
			SortText:   "0" + cmd.Name,
		})
	}
	return items
}
