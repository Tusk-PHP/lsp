package completion

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/container"
	frameworkdrupal "github.com/Tusk-PHP/lsp/internal/framework/drupal"
	frameworksymfony "github.com/Tusk-PHP/lsp/internal/framework/symfony"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

// completeSymfonyParameters offers the container parameters, or for an env
// reference the env keys, starting with what is typed before the cursor at
// pos, each replacing that text and closing the reference when it is open.
func (p *Provider) completeSymfonyParameters(ctx *frameworksymfony.ParameterContext, pos protocol.Position) []protocol.CompletionItem {
	typed := protocol.Range{Start: protocol.Position{Line: pos.Line, Character: pos.Character - len(ctx.Partial)}, End: pos}
	item := func(name, detail string, kind protocol.CompletionItemKind) protocol.CompletionItem {
		return protocol.CompletionItem{
			Label:    name,
			Kind:     kind,
			Detail:   detail,
			SortText: "0" + name,
			TextEdit: &protocol.TextEdit{Range: typed, NewText: name + ctx.Close},
		}
	}
	var items []protocol.CompletionItem
	if ctx.Kind == frameworksymfony.ParameterEnv {
		for _, key := range p.envKeys.Matching(ctx.Partial) {
			items = append(items, item(key.Name, key.DefinedIn, protocol.CompletionItemKindConstant))
		}
		return items
	}
	for _, param := range p.container.Parameters() {
		if hasPrefixFold(param.Name, ctx.Partial) {
			items = append(items, item(param.Name, param.Value, protocol.CompletionItemKindValue))
		}
	}
	for _, param := range frameworksymfony.KernelParameters {
		if hasPrefixFold(param.Name, ctx.Partial) && p.container.Parameter(param.Name) == nil {
			items = append(items, item(param.Name, param.Description, protocol.CompletionItemKindValue))
		}
	}
	return items
}

func hasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix) // not a PHP name
}

// GetYAMLCompletions answers completion in a YAML document: in a Symfony
// config file or a Drupal services file, the services it references with
// `@…` and the container parameters and env keys it references in `%…%`; in a
// Drupal routing or links file, the routes a value may name.
func (p *Provider) GetYAMLCompletions(uri, source string, pos protocol.Position) []protocol.CompletionItem {
	if p.drupalRoutes != nil {
		if ref, ok := frameworkdrupal.YAMLReferenceAt(uri, source, pos); ok && ref.Kind == frameworkdrupal.RouteReference {
			return sanitizeCompletions(p.completeDrupalRoutes(ref.Partial, uri, pos))
		}
	}
	if !container.IsConfigYAML(p.framework, uri) {
		return nil
	}
	if ref, ok := frameworksymfony.YAMLServiceIn(source, pos); ok {
		return sanitizeCompletions(p.completeServiceReferences(ref, pos))
	}
	ctx, ok := frameworksymfony.YAMLParameterIn(source, pos)
	if !ok {
		return nil
	}
	return sanitizeCompletions(p.completeSymfonyParameters(ctx, pos))
}
