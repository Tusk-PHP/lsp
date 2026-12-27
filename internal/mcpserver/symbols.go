package mcpserver

import (
	"fmt"
	"sort"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/symquery"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

type SymbolMatch struct {
	Name   string `json:"name"`
	FQN    string `json:"fqn"`
	Kind   string `json:"kind"`
	URI    string `json:"uri,omitempty"`
	Source string `json:"source"`
}

type SymbolMember struct {
	Name       string `json:"name"`
	FQN        string `json:"fqn"`
	Kind       string `json:"kind"`
	Type       string `json:"type,omitempty"`
	ReturnType string `json:"returnType,omitempty"`
	Virtual    bool   `json:"virtual,omitempty"`
}

type SymbolExplanation struct {
	Symbol                *SymbolMatch   `json:"symbol,omitempty"`
	Type                  string         `json:"type,omitempty"`
	ReturnType            string         `json:"returnType,omitempty"`
	DocComment            string         `json:"docComment,omitempty"`
	InheritanceChain      []string       `json:"inheritanceChain,omitempty"`
	ImplementedInterfaces []string       `json:"implementedInterfaces,omitempty"`
	MemberCount           int            `json:"memberCount,omitempty"`
	Members               []SymbolMember `json:"members,omitempty"`
	Descendants           []string       `json:"descendants,omitempty"`
	Implementors          []string       `json:"implementors,omitempty"`
	NamespaceMembers      []SymbolMatch  `json:"namespaceMembers,omitempty"`
}

type FindSymbolInput struct {
	Query string `json:"query" jsonschema:"symbol name or FQN prefix"`
	Limit int    `json:"limit,omitempty" jsonschema:"max results to return"`
}

type FindSymbolOutput struct {
	Query   string        `json:"query"`
	Results []SymbolMatch `json:"results"`
}

type ExplainSymbolInput struct {
	FQN string `json:"fqn" jsonschema:"fully qualified symbol name"`
}

type FindReferencesInput struct {
	FQN string `json:"fqn" jsonschema:"fully qualified symbol name"`
}

type ReferenceLocation struct {
	URI   string         `json:"uri"`
	Range protocol.Range `json:"range"`
}

type FindReferencesOutput struct {
	FQN        string              `json:"fqn"`
	References []ReferenceLocation `json:"references"`
}

func (s *Service) findSymbols(query string, limit int) []SymbolMatch {
	ws := s.runtime().Workspace
	query = strings.TrimSpace(query)
	if limit <= 0 {
		limit = 20
	}

	seen := map[string]bool{}
	var syms []*symbols.Symbol
	appendUnique := func(items []*symbols.Symbol) {
		for _, sym := range items {
			if sym == nil || seen[sym.FQN] {
				continue
			}
			seen[sym.FQN] = true
			syms = append(syms, sym)
		}
	}

	appendUnique(ws.Index.LookupByName(query))
	appendUnique(ws.Index.SearchByPrefix(query))
	fqnMatches, _ := ws.Index.SearchByFQNPrefix(query)
	appendUnique(fqnMatches)

	sort.Slice(syms, func(i, j int) bool {
		if syms[i].Name != syms[j].Name {
			return syms[i].Name < syms[j].Name
		}
		return syms[i].FQN < syms[j].FQN
	})
	if len(syms) > limit {
		syms = syms[:limit]
	}

	out := make([]SymbolMatch, 0, len(syms))
	for _, sym := range syms {
		out = append(out, SymbolMatch{
			Name:   sym.Name,
			FQN:    sym.FQN,
			Kind:   symbolKindName(sym.Kind),
			URI:    sym.URI,
			Source: symbolSourceName(sym.Source),
		})
	}
	return out
}

func (s *Service) explainSymbol(sym *symbols.Symbol) SymbolExplanation {
	ws := s.runtime().Workspace
	out := SymbolExplanation{
		Symbol:     ptrSymbolMatch(toSymbolMatch(sym)),
		Type:       sym.Type.Text(),
		ReturnType: sym.ReturnType.Text(),
		DocComment: sym.DocComment,
	}

	switch sym.Kind {
	case symbols.KindClass, symbols.KindInterface, symbols.KindTrait, symbols.KindEnum:
		out.InheritanceChain = ws.Index.GetInheritanceChain(sym.FQN)
		out.ImplementedInterfaces = ws.Index.GetImplementedInterfaces(sym.FQN)
		out.Members = memberList(ws.Index.GetClassMembers(sym.FQN))
		out.MemberCount = len(out.Members)
		out.Descendants = symbolFQNs(ws.Index.GetDescendants(sym.FQN))
		out.Implementors = symbolFQNs(ws.Index.GetImplementors(sym.FQN))
	default:
		ns := namespaceOf(sym.FQN)
		if ns != "" {
			out.NamespaceMembers = compactSymbols(ws.Index.GetNamespaceMembers(ns), 20)
		}
	}

	return out
}

func (s *Service) findReferences(fqn string) ([]ReferenceLocation, error) {
	rt := s.runtime()

	sym, ok := symquery.DeclarationByFQN(rt.Workspace.Index, fqn)
	if !ok {
		if rt.Workspace.Index.Lookup(fqn) == nil {
			return nil, fmt.Errorf("symbol %q not found", fqn)
		}
		return nil, fmt.Errorf("symbol %q has no source URI", fqn)
	}
	path, err := symbols.URIToPath(sym.URI)
	if err != nil {
		return nil, fmt.Errorf("symbol %q is not declared in a file: %w", fqn, err)
	}
	if !s.isPathReadable(path) {
		return nil, fmt.Errorf("symbol %q is outside MCP allowed roots or inside denied paths", fqn)
	}

	readSource := func(uri string) (string, bool) {
		path, err := symbols.URIToPath(uri)
		if err != nil || !s.isPathReadable(path) {
			return "", false
		}
		if src := rt.Workspace.Index.GetFileSource(uri); src != "" {
			return src, true
		}
		data, err := textpos.ReadText(path)
		if err != nil {
			return "", false
		}
		return data, true
	}

	locs, ok := symquery.ReferencesByFQN(rt.Workspace.Index, rt.Analyzer, fqn, readSource)
	if !ok {
		return nil, fmt.Errorf("could not read source for symbol %q", fqn)
	}
	out := make([]ReferenceLocation, 0, len(locs))
	for _, loc := range locs {
		out = append(out, ReferenceLocation{URI: loc.URI, Range: loc.Range})
	}
	return out, nil
}

func (s *Service) symbolCatalog() []SymbolMatch {
	all := s.runtime().Workspace.Index.SearchByPrefix("")
	sort.Slice(all, func(i, j int) bool {
		if all[i].FQN != all[j].FQN {
			return all[i].FQN < all[j].FQN
		}
		return all[i].Name < all[j].Name
	})
	out := make([]SymbolMatch, 0, len(all))
	for _, sym := range all {
		if sym.Kind.IsMember() {
			continue
		}
		out = append(out, toSymbolMatch(sym))
	}
	return out
}

func symbolKindName(kind symbols.SymbolKind) string {
	switch kind {
	case symbols.KindClass:
		return "class"
	case symbols.KindInterface:
		return "interface"
	case symbols.KindTrait:
		return "trait"
	case symbols.KindEnum:
		return "enum"
	case symbols.KindFunction:
		return "function"
	case symbols.KindMethod:
		return "method"
	case symbols.KindProperty:
		return "property"
	case symbols.KindConstant:
		return "constant"
	case symbols.KindEnumCase:
		return "enum_case"
	default:
		return "unknown"
	}
}

func toSymbolMatch(sym *symbols.Symbol) SymbolMatch {
	return SymbolMatch{
		Name:   sym.Name,
		FQN:    sym.FQN,
		Kind:   symbolKindName(sym.Kind),
		URI:    sym.URI,
		Source: symbolSourceName(sym.Source),
	}
}

func ptrSymbolMatch(sym SymbolMatch) *SymbolMatch {
	return &sym
}

func memberList(members []*symbols.Symbol) []SymbolMember {
	out := make([]SymbolMember, 0, len(members))
	for _, member := range members {
		out = append(out, SymbolMember{
			Name:       member.Name,
			FQN:        member.FQN,
			Kind:       symbolKindName(member.Kind),
			Type:       member.Type.Text(),
			ReturnType: member.ReturnType.Text(),
			Virtual:    member.IsVirtual(),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].FQN < out[j].FQN })
	return out
}

func symbolFQNs(items []*symbols.Symbol) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, item.FQN)
	}
	sort.Strings(out)
	return out
}

func compactSymbols(items []*symbols.Symbol, limit int) []SymbolMatch {
	if limit > 0 && len(items) > limit {
		items = items[:limit]
	}
	out := make([]SymbolMatch, 0, len(items))
	for _, item := range items {
		out = append(out, toSymbolMatch(item))
	}
	return out
}

func namespaceOf(fqn string) string {
	if idx := strings.LastIndex(fqn, "\\"); idx >= 0 {
		return fqn[:idx]
	}
	return ""
}

func symbolSourceName(source symbols.SymbolSource) string {
	switch source {
	case symbols.SourceProject:
		return "project"
	case symbols.SourceBuiltin:
		return "builtin"
	case symbols.SourceVendor:
		return "vendor"
	default:
		return "unknown"
	}
}
