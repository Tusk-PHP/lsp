package analyzer

import (
	"slices"
	"strings"

	frameworklaravel "github.com/Tusk-PHP/lsp/internal/framework/laravel"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// A virtual member is one no PHP code declares: a PHPDoc tag or a framework
// gives it. A rename changes it where its name is written, in the tag or as
// the method that makes it, and is refused when that is nowhere: a database
// column keeps its name whatever the code calls it.

// renamable reports whether a rename can change the name of sym everywhere.
func (a *Analyzer) renamable(sym *symbols.Symbol) bool {
	target := a.referenceTargetOf(sym)
	if !target.renamable() {
		return false
	}
	if other := frameworklaravel.ModelCounterpart(a.index, sym); other != nil {
		return a.referenceTargetOf(other).renamable()
	}
	if a.livewireViews.IsMember(sym) {
		// getHeadingProperty() has the name of $heading in part of its own.
		if _, links, _ := a.livewireViews.Links(sym); len(links) > 0 {
			return true
		}
	}
	return slices.ContainsFunc(target.family, a.isNamedInCode)
}

// isNamedInCode reports whether member's name is written where it is declared.
func (a *Analyzer) isNamedInCode(member *symbols.Symbol) bool {
	if !member.IsVirtual() {
		return true
	}
	if !hasPlace(member) || a.index.IsIDEHelper(member.URI) || frameworklaravel.IsAccessorOverColumn(member) {
		return false
	}
	src := a.index.GetFileSource(member.URI)
	lines := ast.NewLines(src)
	start, startOK := lines.Offset(member.Range.Start.Line, member.Range.Start.Character, len(src))
	end, endOK := lines.Offset(member.Range.End.Line, member.Range.End.Character, len(src))
	return startOK && endOK && token.EqualFold(strings.TrimPrefix(src[start:end], "$"), strings.TrimPrefix(member.Name, "$"))
}

// hasPlace reports whether member has a place in its file. A virtual one may
// have none, and then its range is empty.
func hasPlace(member *symbols.Symbol) bool {
	return !member.IsVirtual() || member.Range.Start != member.Range.End
}

// unnamedIn are the places in locs that a rename of the members leaves alone:
// where one is declared under another name, and in a file an IDE helper writes.
func (a *Analyzer) unnamedIn(locs []protocol.Location, members ...*symbols.Symbol) func(protocol.Location) bool {
	var unnamed []protocol.Location
	for _, sym := range members {
		for _, member := range a.referenceTargetOf(sym).family {
			if !a.isNamedInCode(member) {
				unnamed = append(unnamed, protocol.Location{URI: member.URI, Range: member.Range})
			}
		}
	}
	helpers := map[string]bool{}
	for _, loc := range locs {
		if _, known := helpers[loc.URI]; !known {
			helpers[loc.URI] = a.index.IsIDEHelper(loc.URI)
		}
	}
	return func(loc protocol.Location) bool { return helpers[loc.URI] || slices.Contains(unnamed, loc) }
}

// checkCounterpart returns why other, the counterpart of sym in its model,
// can't be named newName with it, or nil.
func (a *Analyzer) checkCounterpart(sym, other *symbols.Symbol, newName, uri, source string) error {
	method := sym
	if other.Kind == symbols.KindMethod {
		method = other
	}
	newName = strings.TrimPrefix(newName, "$")
	if frameworklaravel.IsAccessorMethod(method) && (strings.Contains(newName, "_") || frameworklaravel.Snake(newName) != newName) {
		return cantRename(sym, "it is an accessor, whose method and property have the same name only when that is one lowercase word")
	}
	return a.checkSymbolName(other, newName, uri, source)
}
