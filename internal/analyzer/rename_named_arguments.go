package analyzer

import (
	"context"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/scope"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/lexer"
	"github.com/Tusk-PHP/parser/token"
)

// parameterOwner is the function or method that declares the parameter
// binding in uri, or nil when it is a closure's or isn't a parameter: the
// indexed function or method of the scope's name whose name is written in
// the scope before the parameter (a nested declaration's comes after it).
func (a *Analyzer) parameterOwner(uri string, binding *scope.Binding) *symbols.Symbol {
	if binding == nil || binding.Kind != scope.BindingParameter || binding.Scope == nil {
		return nil
	}
	var kind symbols.SymbolKind
	switch binding.Scope.Kind {
	case scope.ScopeFunction:
		kind = symbols.KindFunction
	case scope.ScopeMethod:
		kind = symbols.KindMethod
	default:
		return nil
	}
	var owner *symbols.Symbol
	for _, sym := range a.index.GetFileSymbols(uri) {
		if sym.Kind != kind || !token.EqualFold(sym.Name, binding.Scope.Name) || !containsRange(binding.Scope.Range, sym.Range) || comparePosition(sym.Range.End, binding.Decl.Start) > 0 {
			continue
		}
		if owner == nil || comparePosition(owner.Range.Start, sym.Range.Start) < 0 {
			owner = sym
		}
	}
	return owner
}

// promotedParameterOwner is the constructor that declares the promoted
// property prop, or nil when prop isn't promoted. source is uri's text.
func (a *Analyzer) promotedParameterOwner(prop *symbols.Symbol, uri, source string) *symbols.Symbol {
	_, param := a.promotedParameter(prop, uri, source)
	return a.parameterOwner(prop.URI, param)
}

// promotedParameter is the constructor parameter that declares the promoted
// property prop, with the document it's in, or nil when prop isn't promoted.
// source is uri's text.
func (a *Analyzer) promotedParameter(prop *symbols.Symbol, uri, source string) (*scope.Document, *scope.Binding) {
	if prop.Kind != symbols.KindProperty {
		return nil, nil
	}
	src := source
	if prop.URI != uri {
		src = a.index.GetFileSource(prop.URI)
	}
	doc := scope.Collect(src)
	binding := doc.BindingAt(prop.Range.Start)
	if binding == nil || binding.Name != prop.Name || binding.Scope == nil || !token.EqualFold(binding.Scope.Name, "__construct") {
		return nil, nil
	}
	return doc, binding
}

func containsRange(outer, inner protocol.Range) bool {
	return comparePosition(outer.Start, inner.Start) <= 0 && comparePosition(inner.End, outer.End) <= 0
}

// namedArgumentEdits renames, to newName, the named arguments that pass the
// parameter param (written with its `$`) of callables, a function or methods
// that share it: each `param: …` in a call that resolves to one of them, in any
// file. A constructor's are found in
// `new` (with the class's name, `self`, `static` or a subclass that inherits
// the constructor) and in `parent::__construct(…)`. A call that can't be
// resolved is left as it is. source is uri's text, which may be newer than
// the index's.
func (a *Analyzer) namedArgumentEdits(ctx context.Context, callables []*symbols.Symbol, param, newName string, readDocument func(string) string, uri, source string) map[string][]protocol.TextEdit {
	label, newLabel := strings.TrimPrefix(param, "$"), strings.TrimPrefix(newName, "$")
	if label == "" || label == newLabel || !passesByName(callables[0], param) {
		return nil
	}
	read := func(u string) string {
		if u == uri {
			return source
		}
		if readDocument != nil {
			return indexedText(u, readDocument(u))
		}
		return ""
	}
	uris := slices.DeleteFunc(a.index.GetAllFileURIs(), func(u string) bool { return strings.HasPrefix(u, "builtin://") })
	if !slices.Contains(uris, uri) {
		uris = append(uris, uri)
	}
	labels := a.namedArgumentLabels(ctx, uris, label, read)

	r := a.engine.Resolver()
	changes := map[string][]protocol.TextEdit{}
	for i, found := range labels {
		if len(found) == 0 {
			continue
		}
		u := uris[i]
		src := read(u)
		if src == "" {
			src = a.index.GetFileSource(u)
		}
		doc := sourcectx.NewDocument(u, src, a.index.GrammarOf(u))
		for _, at := range found {
			// The call's named argument is the one just after its colon.
			off := at.label
			call, ok := doc.CallAt(doc.Position(at.colon))
			if !ok || call.Named != label {
				continue
			}
			called := a.calledCallable(r, u, src, call)
			if !slices.ContainsFunc(callables, func(c *symbols.Symbol) bool { return sameSymbol(called, c) }) {
				continue
			}
			changes[u] = append(changes[u], protocol.TextEdit{
				Range:   protocol.Range{Start: doc.Position(off), End: doc.Position(off + uint32(len(label)))},
				NewText: newLabel,
			})
		}
	}
	return changes
}

// passesByName reports whether a call can pass param by its name: a
// variadic parameter takes named arguments under their own names.
func passesByName(callable *symbols.Symbol, param string) bool {
	for _, p := range callable.Params {
		if p.Name == param {
			return !p.IsVariadic
		}
	}
	return false
}

// calledCallable is the function, method or constructor call calls.
func (a *Analyzer) calledCallable(r *resolve.Resolver, uri, source string, call sourcectx.Call) *symbols.Symbol {
	sym := a.calledSymbol(uri, source, call)
	if sym != nil && sym.Kind.IsClassLike() {
		return r.FindAccessedMember(sym.FQN, "__construct", resolve.CallAccess)
	}
	return sym
}

func sameSymbol(a, b *symbols.Symbol) bool {
	return a != nil && b != nil && (a == b || a.Kind == b.Kind && a.URI == b.URI && a.Range == b.Range && token.EqualFold(a.Name, b.Name))
}

type namedLabel struct{ label, colon uint32 }

// namedArgumentLabels finds, in each file of uris, the tokens spelled label
// and followed by a colon, with where that colon ends: the named arguments that may pass a
// parameter of that name. Reading and lexing run on one worker per CPU, as
// they do for references, and stop taking files once ctx is done.
func (a *Analyzer) namedArgumentLabels(ctx context.Context, uris []string, label string, read func(string) string) [][]namedLabel {
	found := make([][]namedLabel, len(uris))
	probe := &symbols.Symbol{Name: label}
	next := atomic.Int64{}
	var wg sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), len(uris)) {
		wg.Go(func() {
			var buf []lexer.Token
			for i := int(next.Add(1) - 1); i < len(uris) && ctx.Err() == nil; i = int(next.Add(1) - 1) {
				src := read(uris[i])
				if src == "" {
					src = a.sourceOf(uris[i], probe, nil)
				}
				if !strings.Contains(src, label) {
					continue
				}
				buf = lexer.AppendLexSource(buf[:0], src, token.Latest)
				code := lexer.Significant(buf)
				for j := 0; j+1 < len(code); j++ {
					if code[j+1].Kind == token.Colon && code[j].Kind.IsSemiReserved() && code[j].Text(src) == label {
						found[i] = append(found[i], namedLabel{label: code[j].Start, colon: code[j+1].End})
					}
				}
			}
		})
	}
	wg.Wait()
	return found
}

// mergeEdits adds more's edits to changes, leaving out any already there.
func mergeEdits(changes, more map[string][]protocol.TextEdit) {
	for u, edits := range more {
		for _, e := range edits {
			if !slices.ContainsFunc(changes[u], func(have protocol.TextEdit) bool { return have.Range == e.Range }) {
				changes[u] = append(changes[u], e)
			}
		}
	}
}
