package analyzer

import (
	"github.com/Tusk-PHP/parser/token"
	"sort"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func protocolSymbolKind(kind symbols.SymbolKind) protocol.SymbolKind {
	switch kind {
	case symbols.KindClass:
		return protocol.SymbolKindClass
	case symbols.KindInterface:
		return protocol.SymbolKindInterface
	case symbols.KindTrait:
		return protocol.SymbolKindClass
	case symbols.KindEnum:
		return protocol.SymbolKindEnum
	case symbols.KindFunction:
		return protocol.SymbolKindFunction
	case symbols.KindMethod:
		return protocol.SymbolKindMethod
	case symbols.KindProperty:
		return protocol.SymbolKindProperty
	case symbols.KindConstant:
		return protocol.SymbolKindConstant
	case symbols.KindEnumCase:
		return protocol.SymbolKindEnumMember
	default:
		return protocol.SymbolKindObject
	}
}

func symbolContainerName(sym *symbols.Symbol) string {
	switch sym.Kind {
	case symbols.KindMethod, symbols.KindProperty, symbols.KindConstant, symbols.KindEnumCase:
		return sym.ParentFQN
	default:
		if idx := strings.LastIndex(sym.FQN, "\\"); idx >= 0 {
			return sym.FQN[:idx]
		}
	}
	return ""
}

func (a *Analyzer) GetDocumentSymbols(uri, source string) []protocol.DocumentSymbol {
	file := sourcectx.IndexedFile(a.index, uri, source)
	if file == nil {
		return nil
	}
	var ds []protocol.DocumentSymbol
	for _, cls := range file.Classes {
		if cls.Name == "" {
			continue
		}
		s := protocol.DocumentSymbol{Name: cls.Name, Kind: protocol.SymbolKindClass,
			Range: mkRange(cls.StartLine), SelectionRange: mkRange(cls.StartLine)}
		for _, m := range cls.Methods {
			if m.Name == "" {
				continue
			}
			s.Children = append(s.Children, protocol.DocumentSymbol{Name: m.Name, Detail: m.Visibility, Kind: protocol.SymbolKindMethod, Range: mkRange(m.StartLine), SelectionRange: mkRange(m.StartLine)})
		}
		for _, p := range cls.Properties {
			if p.Name == "" {
				continue
			}
			s.Children = append(s.Children, protocol.DocumentSymbol{Name: p.Name, Detail: p.Type.Name, Kind: protocol.SymbolKindProperty, Range: mkRange(p.StartLine), SelectionRange: mkRange(p.StartLine)})
		}
		ds = append(ds, s)
	}
	for _, iface := range file.Interfaces {
		if iface.Name == "" {
			continue
		}
		s := protocol.DocumentSymbol{Name: iface.Name, Kind: protocol.SymbolKindInterface, Range: mkRange(iface.StartLine), SelectionRange: mkRange(iface.StartLine)}
		ds = append(ds, s)
	}
	for _, en := range file.Enums {
		if en.Name == "" {
			continue
		}
		ds = append(ds, protocol.DocumentSymbol{Name: en.Name, Kind: protocol.SymbolKindEnum, Range: mkRange(en.StartLine), SelectionRange: mkRange(en.StartLine)})
	}
	for _, fn := range file.Functions {
		if fn.Name == "" {
			continue
		}
		ds = append(ds, protocol.DocumentSymbol{Name: fn.Name, Kind: protocol.SymbolKindFunction, Range: mkRange(fn.StartLine), SelectionRange: mkRange(fn.StartLine)})
	}
	return ds
}

func (a *Analyzer) GetFoldingRanges(uri, source string) []protocol.FoldingRange {
	ranges := parser.ExtractFoldingRanges(source)
	if len(ranges) == 0 {
		return nil
	}
	out := make([]protocol.FoldingRange, 0, len(ranges))
	for _, rng := range ranges {
		out = append(out, protocol.FoldingRange{
			StartLine: rng.StartLine,
			EndLine:   rng.EndLine,
			Kind:      protocol.FoldingRangeKind(rng.Kind),
		})
	}
	return out
}

const maxWorkspaceSymbols = 500

// maxLoadedByName is how many classes a search reads the files of while the
// project is still being indexed.
const maxLoadedByName = 50

func emptyQueryScore(sym *symbols.Symbol) int {
	if sym.IsClassLike() {
		return 0
	}
	return 1
}

func (a *Analyzer) GetWorkspaceSymbols(query string) []protocol.SymbolInformation {
	return WorkspaceSymbols(query, a)
}

type scoredSymbol struct {
	sym   *symbols.Symbol
	score int
}

// WorkspaceSymbols answers workspace/symbol from several projects at once,
// ranked together. A declaration more than one of them indexes is listed once.
func WorkspaceSymbols(query string, projects ...*Analyzer) []protocol.SymbolInformation {
	query = strings.TrimSpace(query)
	scored := matchingIn(query, projects)

	sort.Slice(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score < scored[j].score
		}
		if scored[i].sym.Name != scored[j].sym.Name {
			return scored[i].sym.Name < scored[j].sym.Name
		}
		if scored[i].sym.FQN != scored[j].sym.FQN {
			return scored[i].sym.FQN < scored[j].sym.FQN
		}
		return scored[i].sym.URI < scored[j].sym.URI
	})

	scored = scored[:min(len(scored), maxWorkspaceSymbols)]
	results := make([]protocol.SymbolInformation, 0, len(scored))
	for _, item := range scored {
		sym := item.sym
		results = append(results, protocol.SymbolInformation{
			Name:          sym.Name,
			Kind:          protocolSymbolKind(sym.Kind),
			Location:      protocol.Location{URI: sym.URI, Range: sym.Range},
			ContainerName: symbolContainerName(sym),
		})
	}
	return results
}

func matchingIn(query string, projects []*Analyzer) []scoredSymbol {
	if len(projects) == 1 {
		return projects[0].matchingSymbols(query)
	}
	type declared struct{ uri, fqn string }
	listed := make(map[declared]bool)
	var scored []scoredSymbol
	for _, a := range projects {
		for _, found := range a.matchingSymbols(query) {
			at := declared{uri: found.sym.URI, fqn: found.sym.FQN}
			if !listed[at] {
				listed[at] = true
				scored = append(scored, found)
			}
		}
	}
	return scored
}

// matchingSymbols returns the project's symbols that match query, each name
// once, with how well they match (lower is better).
func (a *Analyzer) matchingSymbols(query string) []scoredSymbol {
	var candidates []*symbols.Symbol
	switch {
	case query == "":
		candidates = a.index.FirstDeclaredByName(maxWorkspaceSymbols, symbols.SymbolKind.IsClassLike)
		candidates = append(candidates, a.index.FirstDeclaredByName(maxWorkspaceSymbols-len(candidates), func(k symbols.SymbolKind) bool { return !k.IsClassLike() })...)
	case strings.Contains(query, "\\"):
		candidates = a.index.SearchByPrefix(query)
		if fqns, _ := a.index.SearchByFQNPrefix(strings.TrimPrefix(query, "\\")); len(fqns) > 0 {
			candidates = append(candidates, fqns...)
		}
	default:
		a.index.LoadClassesByPrefix(query, maxLoadedByName)
		candidates = a.index.SearchByPrefix(query)
	}

	seen := make(map[string]bool, len(candidates))
	scored := make([]scoredSymbol, 0, len(candidates))
	lowerQuery := token.FoldName(query)

	for _, sym := range candidates {
		if sym == nil || sym.FQN == "" || sym.Name == "" || sym.URI == "" || symbols.IsBuiltin(sym) {
			continue
		}
		if seen[sym.FQN] {
			continue
		}
		seen[sym.FQN] = true

		score := 3
		switch {
		case query == "":
			score = emptyQueryScore(sym)
		case token.EqualFold(sym.Name, query):
			score = 0
		case token.EqualFold(sym.FQN, strings.TrimPrefix(query, "\\")):
			score = 1
		case strings.HasPrefix(token.FoldName(sym.Name), lowerQuery):
			score = 2
		}
		scored = append(scored, scoredSymbol{sym: sym, score: score})
	}
	return scored
}

func mkRange(line int) protocol.Range {
	return protocol.Range{Start: protocol.Position{Line: line}, End: protocol.Position{Line: line}}
}
