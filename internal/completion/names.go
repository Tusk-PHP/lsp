package completion

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/config"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func (p *Provider) completeNew(search string, rk nameRanker, file *parser.FileNode, site sourcectx.UseSite) []protocol.CompletionItem {
	var items []protocol.CompletionItem
	imports := p.newImportPlanner(file, site)
	for _, sym := range p.index.SearchByPrefix(search) {
		if sym.Kind != symbols.KindClass {
			continue
		}
		name, edits := imports.class(sym.FQN)
		item := protocol.CompletionItem{Label: sym.Name, Kind: protocol.CompletionItemKindClass, Detail: sym.FQN, InsertText: name + "($0)", InsertTextFormat: 2, SortText: rk.key(sym, sym.Name)}
		item.AdditionalTextEdits = edits
		items = append(items, item)
	}
	return items
}

func (p *Provider) completeUse(search string, rk nameRanker) []protocol.CompletionItem {
	// If typing a namespace path, use namespace-aware completion
	if strings.Contains(search, "\\") {
		return p.completeNamespacePath(search, rk)
	}
	// Otherwise show all top-level namespace segments + global symbols
	var items []protocol.CompletionItem
	_, nsSegs := p.index.SearchByFQNPrefix("")
	for _, seg := range nsSegs {
		if search == "" || token.HasPrefixFold(seg, search) {
			items = append(items, protocol.CompletionItem{
				Label:    seg,
				Kind:     protocol.CompletionItemKindModule,
				Detail:   seg,
				SortText: "0" + seg,
			})
		}
	}
	if search != "" {
		for _, sym := range p.index.SearchByPrefix(search) {
			if sym.Kind == symbols.KindMethod || sym.Kind == symbols.KindProperty {
				continue
			}
			items = append(items, protocol.CompletionItem{Label: sym.FQN, Kind: symKind(sym.Kind), Detail: sym.Name, SortText: rk.key(sym, sym.FQN)})
		}
	}
	return items
}

func (p *Provider) completePipe(rk nameRanker) []protocol.CompletionItem {
	var items []protocol.CompletionItem
	for _, sym := range p.index.SearchByPrefix("") {
		if sym.Kind == symbols.KindFunction && len(sym.Params) > 0 {
			items = append(items, protocol.CompletionItem{Label: sym.Name, Kind: protocol.CompletionItemKindFunction, Detail: formatDetail(sym), SortText: rk.key(sym, sym.Name)})
		}
	}
	return items
}

func (p *Provider) completeAttribute(prefix string, rk nameRanker, file *parser.FileNode, site sourcectx.UseSite) []protocol.CompletionItem {
	attrs := [][2]string{
		{"Override", "PHP 8.3"}, {"Deprecated", "PHP 8.4"}, {"SensitiveParameter", "Sensitive in stack traces"}, {"AllowDynamicProperties", "Allow dynamic props"},
	}
	if config.FeatureFramework(p.framework) == "symfony" {
		attrs = append(attrs, [2]string{"Route", "Define route"}, [2]string{"AsController", "Register controller"}, [2]string{"AsCommand", "Register command"}, [2]string{"Autowire", "Autowire service"}, [2]string{"AsEventListener", "Event listener"}, [2]string{"AsMessageHandler", "Message handler"})
	}
	seen := map[string]bool{}
	var items []protocol.CompletionItem
	for _, a := range attrs {
		seen[a[0]] = true
		items = append(items, protocol.CompletionItem{Label: a[0], Kind: protocol.CompletionItemKindClass, Detail: a[1]})
	}
	// Once the user starts typing a name, surface matching attribute classes
	// from the index (user-defined and vendor attributes like `Char`, `Unique`).
	if prefix != "" && p.index != nil {
		imports := p.newImportPlanner(file, site)
		for _, sym := range p.index.SearchByPrefix(prefix) {
			if sym == nil || sym.Kind != symbols.KindClass || seen[sym.Name] {
				continue
			}
			seen[sym.Name] = true
			item := protocol.CompletionItem{
				Label:    sym.Name,
				Kind:     protocol.CompletionItemKindClass,
				Detail:   sym.FQN,
				SortText: rk.key(sym, sym.Name),
			}
			name, edits := imports.class(sym.FQN)
			if name != sym.Name {
				item.InsertText = name
			}
			item.AdditionalTextEdits = edits
			items = append(items, item)
		}
	}
	return items
}

func (p *Provider) completeNamespacePath(search string, rk nameRanker) []protocol.CompletionItem {
	var items []protocol.CompletionItem

	// Strip leading \ for absolute namespace paths
	fqnPrefix := strings.TrimPrefix(search, "\\")

	// Ensure trailing \ so we search within the namespace
	if !strings.HasSuffix(fqnPrefix, "\\") {
		// User is mid-segment: "Illuminate\Fo" → search prefix "Illuminate\" with filter "Fo"
		if idx := strings.LastIndex(fqnPrefix, "\\"); idx >= 0 {
			nsPrefix := fqnPrefix[:idx+1] // "Illuminate\"
			filter := token.FoldName(fqnPrefix[idx+1:])
			syms, nsSegs := p.index.SearchByFQNPrefix(nsPrefix)

			// Add matching namespace segments
			for _, seg := range nsSegs {
				if filter == "" || strings.HasPrefix(token.FoldName(seg), filter) {
					items = append(items, protocol.CompletionItem{
						Label:    seg,
						Kind:     protocol.CompletionItemKindModule,
						Detail:   nsPrefix + seg,
						SortText: "0" + seg,
					})
				}
			}
			// Add matching direct symbols
			for _, sym := range syms {
				if filter != "" && !strings.HasPrefix(token.FoldName(sym.Name), filter) {
					continue
				}
				item := protocol.CompletionItem{
					Label:    sym.Name,
					Kind:     symKind(sym.Kind),
					Detail:   sym.FQN,
					SortText: rk.key(sym, sym.Name),
				}
				if sym.Kind == symbols.KindFunction {
					item.InsertText = sym.Name + "($0)"
					item.InsertTextFormat = 2
				}
				items = append(items, item)
			}
			return items
		}
	}

	// Exact namespace prefix with trailing \
	syms, nsSegs := p.index.SearchByFQNPrefix(fqnPrefix)

	// Add child namespace segments
	for _, seg := range nsSegs {
		items = append(items, protocol.CompletionItem{
			Label:    seg,
			Kind:     protocol.CompletionItemKindModule,
			Detail:   fqnPrefix + seg,
			SortText: "0" + seg,
		})
	}
	// Add direct symbols in this namespace
	for _, sym := range syms {
		item := protocol.CompletionItem{
			Label:    sym.Name,
			Kind:     symKind(sym.Kind),
			Detail:   sym.FQN,
			SortText: rk.key(sym, sym.Name),
		}
		if sym.Kind == symbols.KindFunction {
			item.InsertText = sym.Name + "($0)"
			item.InsertTextFormat = 2
		}
		items = append(items, item)
	}
	return items
}

func (p *Provider) completeGlobal(prefix string, rk nameRanker, file *parser.FileNode, site sourcectx.UseSite) []protocol.CompletionItem {
	var items []protocol.CompletionItem
	words := strings.Fields(strings.TrimSpace(prefix))
	search := ""
	if len(words) > 0 {
		search = words[len(words)-1]
	}
	lsearch := token.FoldName(search)
	// PHP primitive types — highest priority
	for _, t := range []string{"string", "int", "float", "bool", "array", "object", "callable", "iterable", "void", "never", "null", "mixed", "self", "static", "true", "false"} {
		if search == "" || strings.HasPrefix(t, lsearch) {
			items = append(items, protocol.CompletionItem{Label: t, Kind: protocol.CompletionItemKindTypeParameter, SortText: keywordKey(t)})
		}
	}
	for _, kw := range []string{"abstract", "class", "const", "enum", "extends", "final", "fn", "for", "foreach", "function", "if", "implements", "interface", "match", "namespace", "new", "private", "protected", "public", "readonly", "return", "switch", "throw", "trait", "try", "use", "while", "yield"} {
		if search == "" || strings.HasPrefix(kw, lsearch) {
			items = append(items, protocol.CompletionItem{Label: kw, Kind: protocol.CompletionItemKindKeyword, SortText: keywordKey(kw)})
		}
	}
	var imports *importPlanner
	constants := map[string]constantSlot{}
	addConstant := func(sym *symbols.Symbol, label string, reach constantReach) {
		slot, seen := constants[label]
		if seen && slot.reach >= reach {
			return
		}
		if !seen {
			slot.at = len(items)
			items = append(items, protocol.CompletionItem{})
		}
		items[slot.at] = constantItem(sym, label, rk)
		constants[label] = constantSlot{at: slot.at, reach: reach}
	}
	for _, u := range importedConstants(file, lsearch) {
		if sym := p.index.Lookup(u.FullName); sym != nil && sym.Kind == symbols.KindConstant && sym.ParentFQN == "" {
			addConstant(sym, u.Alias, reachImported)
		}
	}
	for _, sym := range p.index.SearchByPrefix(search) {
		// In standalone context only show callable/referenceable symbols:
		// functions, classes, interfaces, enums, traits
		switch sym.Kind {
		case symbols.KindFunction:
			// Skip magic methods and namespaced functions that are likely
			// class methods misidentified by the parser (real global helpers
			// like collect(), config() have no namespace in their FQN)
			if strings.HasPrefix(sym.Name, "__") {
				continue
			}
			if sym.ParentFQN != "" {
				continue
			}
			// Namespaced functions from vendor are almost always parser leaks
			// (class methods that escaped their class body). Skip them unless
			// they're from the project source.
			if strings.Contains(sym.FQN, "\\") && sym.Source == symbols.SourceVendor {
				continue
			}
			item := protocol.CompletionItem{Label: sym.Name, Kind: symKind(sym.Kind), Detail: sym.FQN, SortText: rk.key(sym, sym.Name)}
			item.InsertText = sym.Name + "($0)"
			item.InsertTextFormat = 2
			items = append(items, item)
		case symbols.KindConstant:
			if sym.ParentFQN != "" {
				continue
			}
			if reach, ok := unqualifiedReach(sym.FQN, file); ok {
				addConstant(sym, sym.Name, reach)
			}
		case symbols.KindClass, symbols.KindInterface, symbols.KindEnum, symbols.KindTrait:
			// Only show type-level symbols when user is actively typing a name
			if search != "" {
				if imports == nil {
					imports = p.newImportPlanner(file, site)
				}
				item := protocol.CompletionItem{Label: sym.Name, Kind: symKind(sym.Kind), Detail: sym.FQN, SortText: rk.key(sym, sym.Name)}
				name, edits := imports.class(sym.FQN)
				if name != sym.Name {
					item.InsertText = name
				}
				item.AdditionalTextEdits = edits
				items = append(items, item)
			}
		}
	}
	return items
}

func importedConstants(file *parser.FileNode, lsearch string) []parser.UseNode {
	if file == nil {
		return nil
	}
	var uses []parser.UseNode
	for _, u := range file.Uses {
		if u.Kind == "const" && strings.HasPrefix(token.FoldName(u.Alias), lsearch) {
			uses = append(uses, u)
		}
	}
	return uses
}

// constantReach is how a bare constant name reaches a constant, in the order
// PHP tries them: an import first, then the current namespace, then the
// global namespace.
type constantReach int

const (
	reachGlobal constantReach = iota
	reachNamespace
	reachImported
)

type constantSlot struct {
	at    int
	reach constantReach
}

func unqualifiedReach(fqn string, file *parser.FileNode) (constantReach, bool) {
	ns := ""
	if i := strings.LastIndexByte(fqn, '\\'); i >= 0 {
		ns = fqn[:i]
	}
	switch {
	case ns == "":
		return reachGlobal, true
	case file != nil && ns == file.Namespace:
		return reachNamespace, true
	}
	return 0, false
}

func constantItem(sym *symbols.Symbol, label string, rk nameRanker) protocol.CompletionItem {
	detail := sym.Type
	if sym.Value() != "" {
		detail = sym.Value()
	}
	return protocol.CompletionItem{Label: label, Kind: protocol.CompletionItemKindConstant, Detail: detail, SortText: rk.key(sym, label)}
}
