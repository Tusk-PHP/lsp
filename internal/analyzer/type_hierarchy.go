package analyzer

import (
	"context"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// PrepareTypeHierarchy is the class-like at pos: at its declaration, a use of
// its name, or self, static or parent standing for it. Sources are the texts
// the ranges were found in, by URI.
func (a *Analyzer) PrepareTypeHierarchy(uri, source string, pos protocol.Position, readDocument func(string) string) ([]protocol.TypeHierarchyItem, map[string]string) {
	r := a.engine.Resolver()
	places := a.classPlaces(readDocument)
	if item, ok := a.typeHierarchyItem(a.resolveDefinitionSymbol(r, uri, source, pos).sym, places); ok {
		return []protocol.TypeHierarchyItem{item}, places.sources
	}
	return nil, nil
}

// Supertypes are the parent, interfaces and traits item's class-like names
// itself. A PHP builtin has nowhere to open, so it's no item: the detail of
// the item below it names it. Sources are the texts the ranges were found in,
// by URI. Once ctx is done no more files are read, and the items are
// incomplete.
func (a *Analyzer) Supertypes(ctx context.Context, item protocol.TypeHierarchyItem, readDocument func(string) string) ([]protocol.TypeHierarchyItem, map[string]string) {
	return a.typeHierarchyItems(ctx, item, a.index.DirectSupertypes, readDocument)
}

// Subtypes are the class-likes that extend, implement or use item's, one level
// down, returned as Supertypes returns its own.
func (a *Analyzer) Subtypes(ctx context.Context, item protocol.TypeHierarchyItem, readDocument func(string) string) ([]protocol.TypeHierarchyItem, map[string]string) {
	return a.typeHierarchyItems(ctx, item, a.index.DirectSubtypes, readDocument)
}

func (a *Analyzer) typeHierarchyItems(ctx context.Context, item protocol.TypeHierarchyItem, related func(string) []string, readDocument func(string) string) ([]protocol.TypeHierarchyItem, map[string]string) {
	items := make([]protocol.TypeHierarchyItem, 0)
	places := a.classPlaces(readDocument)
	for _, fqn := range related(a.typeHierarchyFQN(item)) {
		if ctx.Err() != nil {
			break
		}
		if next, ok := a.typeHierarchyItem(a.classLike(fqn), places); ok {
			items = append(items, next)
		}
	}
	return items, places.sources
}

// typeHierarchyFQN is the class-like item stands for. A client may send an
// item back without its data: it's then the one whose name starts where the
// item's does, or "" when none does.
func (a *Analyzer) typeHierarchyFQN(item protocol.TypeHierarchyItem) string {
	if item.Data.FQN != "" {
		return item.Data.FQN
	}
	for _, sym := range a.index.GetFileSymbols(item.URI) {
		if sym.IsClassLike() && sym.Range.Start == item.SelectionRange.Start {
			return sym.FQN
		}
	}
	return ""
}

func (a *Analyzer) classLike(fqn string) *symbols.Symbol {
	return a.index.LookupFold(fqn, (*symbols.Symbol).IsClassLike)
}

func (a *Analyzer) typeHierarchyItem(sym *symbols.Symbol, places *classPlaces) (protocol.TypeHierarchyItem, bool) {
	loc := symbolLocation(sym)
	if loc == nil || !sym.IsClassLike() {
		return protocol.TypeHierarchyItem{}, false
	}
	name, declaration := places.of(sym)
	item := protocol.TypeHierarchyItem{
		Name:           sym.Name,
		Kind:           protocolSymbolKind(sym.Kind),
		Detail:         a.typeHierarchyDetail(sym),
		URI:            loc.URI,
		Range:          declaration,
		SelectionRange: name,
		Data:           protocol.TypeHierarchyData{FQN: sym.FQN},
	}
	if sym.IsDeprecated() {
		item.Tags = []protocol.SymbolTag{protocol.SymbolTagDeprecated}
	}
	return item, true
}

// typeHierarchyDetail is sym's namespace and its builtin supertypes, which
// can't be items of their own: `App · extends Exception, implements Countable`.
func (a *Analyzer) typeHierarchyDetail(sym *symbols.Symbol) string {
	var builtins []string
	add := func(keyword string, fqns ...string) {
		for _, fqn := range fqns {
			if super := a.classLike(fqn); symbols.IsBuiltin(super) {
				builtins = append(builtins, keyword+super.FQN)
				keyword = ""
			}
		}
	}
	add("extends ", sym.Extends())
	if sym.Kind == symbols.KindInterface {
		add("extends ", sym.Implements()...)
	} else {
		add("implements ", sym.Implements()...)
	}
	namespace, supertypes := symbolContainerName(sym), strings.Join(builtins, ", ")
	if namespace == "" || supertypes == "" {
		return namespace + supertypes
	}
	return namespace + " · " + supertypes
}

// classPlaces finds where class-likes are written, reading and parsing each
// file once.
type classPlaces struct {
	index        *symbols.Index
	readDocument func(string) string
	files        map[string]map[string][]sourcectx.ClassLike // by URI, then FQN
	sources      map[string]string                           // the files' texts, by URI
}

func (a *Analyzer) classPlaces(readDocument func(string) string) *classPlaces {
	return &classPlaces{index: a.index, readDocument: readDocument, files: map[string]map[string][]sourcectx.ClassLike{}, sources: map[string]string{}}
}

// of is where sym's name and its whole declaration are, in the open document's
// text when its file is open. A class that text doesn't declare, or whose file
// can't be read, is at the name the index has for both.
func (p *classPlaces) of(sym *symbols.Symbol) (name, declaration protocol.Range) {
	declared := p.in(sym.URI)[sym.FQN]
	if len(declared) == 0 {
		return sym.Range, sym.Range
	}
	place := declared[0]
	for _, other := range declared[1:] {
		// Declared more than once, as in the branches of an if.
		if other.Name.Start == sym.Range.Start {
			place = other
		}
	}
	return place.Name, place.Range
}

func (p *classPlaces) in(uri string) map[string][]sourcectx.ClassLike {
	if classes, ok := p.files[uri]; ok {
		return classes
	}
	var src string
	if p.readDocument != nil {
		src = p.readDocument(uri)
	}
	if src == "" {
		src = p.index.GetFileSource(uri)
	}
	classes := map[string][]sourcectx.ClassLike{}
	if src != "" {
		p.sources[uri] = src
		for _, c := range sourcectx.IndexedDocument(p.index, uri, indexedText(uri, src)).ClassLikes() {
			classes[c.FQN] = append(classes[c.FQN], c)
		}
	}
	p.files[uri] = classes
	return classes
}
