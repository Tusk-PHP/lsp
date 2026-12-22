package analyzer

import (
	"cmp"
	"context"
	"path"
	"slices"

	"github.com/Tusk-PHP/lsp/internal/indexing"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/token"
)

// PrepareCallHierarchy is the function or method at pos, at its declaration
// or a call of it; on the class of `new Class(…)` it's Class's constructor.
func (a *Analyzer) PrepareCallHierarchy(uri, source string, pos protocol.Position) []protocol.CallHierarchyItem {
	r := a.engine.ResolverFor(uri, source)
	sym := a.resolveDefinitionSymbol(r, uri, source, pos).sym
	if sym != nil && sym.IsClassLike() {
		doc := sourcectx.IndexedDocument(a.index, uri, source)
		if !slices.ContainsFunc(doc.CallSites(), func(site sourcectx.CallSite) bool { return site.New && contains(site.Range, pos) }) {
			return nil
		}
		sym = r.FindMember(sym.FQN, "__construct")
	}
	if item, ok := callHierarchyItem(sym); ok {
		return []protocol.CallHierarchyItem{item}
	}
	return nil
}

// IncomingCalls are the functions and methods that call item's, found as
// find references finds it, with where each makes the calls. A call from a
// file's top-level code or a template comes from the file. Sources are the
// texts the ranges were found in, by URI. Once ctx is done the workspace
// scan stops taking files, and the calls found are incomplete.
func (a *Analyzer) IncomingCalls(ctx context.Context, item protocol.CallHierarchyItem, readDocument func(string) string) ([]protocol.CallHierarchyIncomingCall, map[string]string) {
	sym := a.callable(item)
	if sym == nil {
		return nil, nil
	}
	r := a.engine.Resolver()
	refs := a.findSymbolOccurrences(ctx, r, sym, readDocument, "", "")
	byURI := map[string][]protocol.Range{}
	for _, loc := range refs.Locations {
		byURI[loc.URI] = append(byURI[loc.URI], loc.Range)
	}
	if token.EqualFold(sym.Name, "__construct") {
		// `new Class(…)` calls the constructor by the class's name.
		if class := a.index.Lookup(sym.ParentFQN); class != nil {
			classRefs := a.findSymbolOccurrences(ctx, r, class, readDocument, "", "")
			for _, loc := range classRefs.Locations {
				byURI[loc.URI] = append(byURI[loc.URI], loc.Range)
			}
			for uri, src := range classRefs.Sources {
				refs.Sources[uri], refs.docs[uri] = src, classRefs.docs[uri]
			}
		}
	}
	var calls []protocol.CallHierarchyIncomingCall
	for uri, ranges := range byURI {
		doc, ok := refs.docs[uri]
		if indexing.IsBlade(uri) {
			// The class a view may start with makes calls as any other does.
			inClass := func(rng protocol.Range) bool { return ok && comparePositions(rng.Start, endOf(doc)) < 0 }
			markup := slices.DeleteFunc(slices.Clone(ranges), inClass)
			if len(markup) > 0 {
				calls = append(calls, protocol.CallHierarchyIncomingCall{From: fileCallHierarchyItem(uri), FromRanges: markup})
			}
			ranges = slices.DeleteFunc(ranges, func(rng protocol.Range) bool { return !inClass(rng) })
		}
		if !ok {
			continue // only declarations were found there
		}
		calls = append(calls, a.incomingCallsIn(doc, ranges)...)
	}
	slices.SortFunc(calls, func(x, y protocol.CallHierarchyIncomingCall) int {
		return cmp.Or(cmp.Compare(x.From.URI, y.From.URI), comparePositions(x.FromRanges[0].Start, y.FromRanges[0].Start))
	})
	return calls, refs.Sources
}

func endOf(doc *sourcectx.Document) protocol.Position {
	tokens := doc.Tokens()
	return doc.Position(tokens[len(tokens)-1].End)
}

// incomingCallsIn groups the references in one file that are calls by the
// function or method they're made in.
func (a *Analyzer) incomingCallsIn(doc *sourcectx.Document, refs []protocol.Range) []protocol.CallHierarchyIncomingCall {
	uri := doc.URI()
	sites, callables := doc.CallSites(), doc.Callables()
	declared := a.index.GetFileSymbols(uri)
	var calls []protocol.CallHierarchyIncomingCall
	from := map[protocol.Position]int{}
	for _, ref := range refs {
		if !slices.ContainsFunc(sites, func(site sourcectx.CallSite) bool { return contains(site.Range, ref.Start) }) {
			continue
		}
		caller, key := fileCallHierarchyItem(uri), protocol.Position{Line: -1}
		// The last callable around the call is the innermost one.
		for i := len(callables) - 1; i >= 0; i-- {
			if c := callables[i]; contains(c.Range, ref.Start) {
				if item, ok := callHierarchyItem(declaredAt(declared, c.Name.Start)); ok {
					caller, key = item, c.Name.Start
				}
				break
			}
		}
		if i, ok := from[key]; ok {
			calls[i].FromRanges = append(calls[i].FromRanges, ref)
			continue
		}
		from[key] = len(calls)
		calls = append(calls, protocol.CallHierarchyIncomingCall{From: caller, FromRanges: []protocol.Range{ref}})
	}
	return calls
}

// OutgoingCalls are the functions and methods item's body calls, resolved
// as go to definition resolves each call, with where it calls them. Calls
// whose target can't be resolved, or is a PHP builtin, are left out.
func (a *Analyzer) OutgoingCalls(item protocol.CallHierarchyItem, readDocument func(string) string) []protocol.CallHierarchyOutgoingCall {
	sym := a.callable(item)
	if sym == nil {
		return nil
	}
	var src string
	if readDocument != nil {
		src = indexedText(sym.URI, readDocument(sym.URI))
	}
	if src == "" {
		src = a.index.GetFileSource(sym.URI)
	}
	doc := sourcectx.IndexedDocument(a.index, sym.URI, src)
	i := slices.IndexFunc(doc.Callables(), func(c sourcectx.Callable) bool { return c.Name.Start == sym.Range.Start })
	if i < 0 {
		return nil
	}
	body := doc.Callables()[i].Range
	r := a.engine.ResolverFor(sym.URI, src)
	var calls []protocol.CallHierarchyOutgoingCall
	to := map[string]int{}
	for _, site := range doc.CallSites() {
		if !contains(body, site.Range.Start) {
			continue
		}
		callee := a.resolveSymbolAt(r, doc.NameAt(site.Range.Start), src)
		if site.New && callee != nil && callee.IsClassLike() {
			callee = r.FindMember(callee.FQN, "__construct")
		}
		item, ok := callHierarchyItem(callee)
		if !ok {
			continue
		}
		if i, ok := to[callee.FQN]; ok {
			calls[i].FromRanges = append(calls[i].FromRanges, site.Range)
			continue
		}
		to[callee.FQN] = len(calls)
		calls = append(calls, protocol.CallHierarchyOutgoingCall{To: item, FromRanges: []protocol.Range{site.Range}})
	}
	return calls
}

// callable is the function or method item names.
func (a *Analyzer) callable(item protocol.CallHierarchyItem) *symbols.Symbol {
	if item.Data.FQN == "" {
		return nil
	}
	sym := a.index.Lookup(item.Data.FQN)
	if _, ok := callHierarchyItem(sym); !ok {
		return nil
	}
	return sym
}

func callHierarchyItem(sym *symbols.Symbol) (protocol.CallHierarchyItem, bool) {
	loc := symbolLocation(sym)
	if loc == nil || sym.Kind != symbols.KindFunction && sym.Kind != symbols.KindMethod {
		return protocol.CallHierarchyItem{}, false
	}
	item := protocol.CallHierarchyItem{
		Name:           sym.Name,
		Kind:           protocolSymbolKind(sym.Kind),
		Detail:         symbolContainerName(sym),
		URI:            loc.URI,
		Range:          loc.Range,
		SelectionRange: loc.Range,
		Data:           protocol.TypeHierarchyData{FQN: sym.FQN},
	}
	if sym.Kind == symbols.KindMethod && token.EqualFold(sym.Name, "__construct") {
		item.Kind = protocol.SymbolKindConstructor
	}
	if sym.IsDeprecated() {
		item.Tags = []protocol.SymbolTag{protocol.SymbolTagDeprecated}
	}
	return item, true
}

// fileCallHierarchyItem stands for the top-level code of the file at uri.
func fileCallHierarchyItem(uri string) protocol.CallHierarchyItem {
	return protocol.CallHierarchyItem{Name: path.Base(uri), Kind: protocol.SymbolKindFile, URI: uri}
}

// declaredAt is the function or method among declared whose name starts at pos.
func declaredAt(declared []*symbols.Symbol, pos protocol.Position) *symbols.Symbol {
	for _, sym := range declared {
		if (sym.Kind == symbols.KindFunction || sym.Kind == symbols.KindMethod) && sym.Range.Start == pos {
			return sym
		}
	}
	return nil
}

func contains(r protocol.Range, pos protocol.Position) bool {
	return comparePositions(r.Start, pos) <= 0 && comparePositions(pos, r.End) <= 0
}

func comparePositions(x, y protocol.Position) int {
	return cmp.Or(cmp.Compare(x.Line, y.Line), cmp.Compare(x.Character, y.Character))
}
