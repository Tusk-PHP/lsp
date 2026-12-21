package completion

import (
	"fmt"
	"github.com/Tusk-PHP/parser/token"
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/container"
	"github.com/Tusk-PHP/lsp/internal/framework/drupal"
	frameworksymfony "github.com/Tusk-PHP/lsp/internal/framework/symfony"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
)

func isContainerArg(arg ast.CallArg, src string) bool {
	if arg.Index != 0 || arg.InArray {
		return false
	}
	if slices.Contains(container.ResolvingFunctions, arg.Function) || drupal.IsServiceArg(arg) {
		return true
	}
	if arg.Static || !slices.Contains(container.ResolvingMethods, arg.Method) {
		return false
	}
	switch recv := arg.Receiver.(type) {
	case *ast.Variable:
		return recv.Bounds().Text(src) == "$container"
	case *ast.PropertyFetch:
		this, ok := recv.Object.(*ast.Variable)
		return arg.Method == "make" && ok && this.Bounds().Text(src) == "$this" && recv.Name.Bounds().Text(src) == "app"
	}
	return false
}

// completeContainerResolve returns completion items for container resolution calls.
// quoteCtx is the opening quote character already typed ("'" or "\""), or empty
// if the user hasn't typed a quote yet. String bindings get wrapped in quotes
// accordingly.
func (p *Provider) completeContainerResolve(source, filter, quoteCtx string, file *parser.FileNode, rk nameRanker) []protocol.CompletionItem {
	var items []protocol.CompletionItem
	lfilter := token.FoldName(filter)

	q := "'"
	if quoteCtx == "\"" {
		q = "\""
	}

	var bindings map[string]*container.ServiceBinding
	if p.container != nil {
		bindings = p.container.GetBindings()
		for abstract, binding := range bindings {
			if lfilter != "" && !strings.HasPrefix(token.FoldName(abstract), lfilter) {
				parts := strings.Split(abstract, "\\")
				shortName := parts[len(parts)-1]
				if !strings.HasPrefix(token.FoldName(shortName), lfilter) {
					continue
				}
			}
			resolved := p.container.ResolveDependency(abstract)
			if resolved == nil {
				resolved = binding
			}
			d := fmt.Sprintf("-> %s", resolved.Concrete)
			if binding.Alias != "" {
				d += fmt.Sprintf(" (alias of %s)", binding.Alias)
			}
			if resolved.Singleton {
				d += " (singleton)"
			}
			label := abstract
			sortText := "1" + abstract

			var insertText string
			if !strings.Contains(abstract, "\\") {
				sortText = "0" + abstract
			}
			if quoteCtx != "" {
				insertText = abstract
			} else {
				insertText = q + abstract + q
			}

			items = append(items, protocol.CompletionItem{
				Label:      label,
				Kind:       protocol.CompletionItemKindValue,
				Detail:     d,
				InsertText: insertText,
				SortText:   sortText,
			})
		}
	}

	for _, sym := range p.index.SearchByPrefix(filter) {
		switch sym.Kind {
		case symbols.KindClass, symbols.KindInterface, symbols.KindEnum:
			if _, bound := bindings[sym.FQN]; bound {
				continue
			}
			insertName := sym.FQN
			if file != nil {
				for _, u := range file.Uses {
					if u.FullName == sym.FQN {
						insertName = u.Alias
						break
					}
				}
			}
			classInsert := insertName + "::class"
			if quoteCtx != "" {
				classInsert = insertName + "::class"
			}
			items = append(items, protocol.CompletionItem{
				Label:      sym.Name + "::class",
				Kind:       protocol.CompletionItemKindClass,
				Detail:     sym.FQN,
				InsertText: classInsert,
				SortText:   rk.key(sym, sym.Name),
			})
		}
	}

	return items
}

// completeServiceReferences offers the service ids starting with what is
// typed of a YAML `@…` reference, each replacing it. Class-named services
// come after the dotted ids.
func (p *Provider) completeServiceReferences(ref *frameworksymfony.ServiceReference, pos protocol.Position) []protocol.CompletionItem {
	if p.container == nil {
		return nil
	}
	typed := protocol.Range{Start: protocol.Position{Line: pos.Line, Character: pos.Character - len(ref.Partial)}, End: protocol.Position{Line: pos.Line, Character: pos.Character - len(ref.Partial) + len(ref.Name)}}
	var items []protocol.CompletionItem
	for id, binding := range p.container.GetBindings() {
		if !hasPrefixFold(id, ref.Partial) {
			continue
		}
		concrete := binding.Concrete
		if resolved := p.container.ResolveDependency(id); resolved != nil {
			concrete = resolved.Concrete
		}
		sortText := "0" + id
		if strings.Contains(id, `\`) {
			sortText = "1" + id
		}
		items = append(items, protocol.CompletionItem{
			Label:    id,
			Kind:     protocol.CompletionItemKindValue,
			Detail:   "-> " + concrete,
			SortText: sortText,
			TextEdit: &protocol.TextEdit{Range: typed, NewText: id},
		})
	}
	return items
}
