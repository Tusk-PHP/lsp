package analyzer

import (
	"context"
	"slices"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// CodeLenses are the lenses of the document at uri: the references to each
// class, interface, trait, enum, method and function it declares, and the
// implementations of its interfaces, abstract classes and abstract methods.
// Nothing is counted here: CodeLensLocations finds what a lens stands for.
func (a *Analyzer) CodeLenses(uri, source string) []protocol.CodeLens {
	file := sourcectx.IndexedFile(a.index, uri, source)
	if file == nil {
		return nil
	}
	var lenses []protocol.CodeLens
	add := func(fqn, name string, line, col int, implementable bool) {
		lens := protocol.CodeLens{
			Range: protocol.Range{Start: protocol.Position{Line: line, Character: col}, End: protocol.Position{Line: line, Character: col + len(name)}},
			Data:  protocol.CodeLensData{URI: uri, FQN: fqn},
		}
		lenses = append(lenses, lens)
		if implementable {
			lens.Data.Implementations = true
			lenses = append(lenses, lens)
		}
	}
	addMethods := func(class string, methods []parser.MethodNode, inInterface bool) {
		for _, m := range methods {
			add(class+"::"+m.Name, m.Name, m.StartLine, m.StartCol, inInterface || m.IsAbstract)
		}
	}
	for _, c := range file.Classes {
		add(c.FullName, c.Name, c.StartLine, c.StartCol, c.IsAbstract)
		addMethods(c.FullName, c.Methods, false)
	}
	for _, i := range file.Interfaces {
		add(i.FullName, i.Name, i.StartLine, i.StartCol, true)
		addMethods(i.FullName, i.Methods, true)
	}
	for _, t := range file.Traits {
		add(t.FullName, t.Name, t.StartLine, t.StartCol, false)
		addMethods(t.FullName, t.Methods, false)
	}
	for _, e := range file.Enums {
		add(e.FullName, e.Name, e.StartLine, e.StartCol, false)
		addMethods(e.FullName, e.Methods, false)
	}
	for _, f := range file.Functions {
		add(f.FullName, f.Name, f.StartLine, f.StartCol, false)
	}
	return lenses
}

// CodeLensLocations are the locations a lens counts: what go to
// implementation finds on its declaration, or what find references finds,
// without the declarations that lists too. Once ctx is done there are none.
func (a *Analyzer) CodeLensLocations(ctx context.Context, lens protocol.CodeLensData, readDocument func(string) string) References {
	sym := a.index.Lookup(lens.FQN)
	if sym == nil || symbols.IsBuiltin(sym) {
		return References{}
	}
	r := a.engine.Resolver()
	if lens.Implementations {
		return References{Locations: a.implementationsOf(r, sym)}
	}
	refs := a.symbolReferences(ctx, r, sym, readDocument, "", "")
	declared := map[protocol.Location]bool{}
	for _, loc := range a.referenceTargetOf(sym).declarations() {
		declared[loc] = true
	}
	refs.Locations = slices.DeleteFunc(refs.Locations, func(loc protocol.Location) bool { return declared[loc] || slices.Contains(refs.linked, loc) })
	return refs
}
