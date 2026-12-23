package analyzer

import (
	"fmt"
	"slices"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/scope"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/token"
)

// parameterSharers are the methods that share the parameter param (written with
// its `$`) of owner, owner first: those it overrides or implements, and those
// that override or implement it, that have a parameter of that name. PHP takes
// a named argument by the name it has in the method of the object at hand,
// whatever the variable is declared as, so a call through an interface works
// only while they all agree on it.
//
// It's owner alone for a function and a constructor, which a call names by its
// own class, and when one of the methods can't be changed, as a vendor's
// interface: the others keep agreeing with that.
func (a *Analyzer) parameterSharers(owner *symbols.Symbol, param string) []*symbols.Symbol {
	alone := []*symbols.Symbol{owner}
	if owner.Kind != symbols.KindMethod || token.EqualFold(owner.Name, "__construct") || !passesByName(owner, param) {
		return alone
	}
	family := slices.DeleteFunc(a.index.MemberFamily(owner), func(m *symbols.Symbol) bool { return !passesByName(m, param) })
	sharers := a.index.LinkedMembers(owner, family)
	if !(referenceTarget{family: sharers}).renamable() {
		return alone
	}
	return sharers
}

// sharedParameterEdits renames the parameter param to newName, both with their
// `$`, in each of methods, or returns why one of them can't have it.
func (a *Analyzer) sharedParameterEdits(methods []*symbols.Symbol, param, newName string, read func(string) string) (map[string][]protocol.TextEdit, error) {
	changes := map[string][]protocol.TextEdit{}
	docs := map[string]*scope.Document{}
	for _, method := range methods {
		doc := docs[method.URI]
		if doc == nil {
			doc = scope.Collect(read(method.URI))
			docs[method.URI] = doc
		}
		i := slices.IndexFunc(doc.Bindings, func(b *scope.Binding) bool {
			return b.Name == param && sameSymbol(a.parameterOwner(method.URI, b), method)
		})
		if i < 0 {
			continue // its file changed since it was indexed
		}
		if err := checkVariableIsFree(doc, doc.Bindings[i], newName); err != nil {
			return nil, fmt.Errorf("%s shares the parameter: %w", method.FQN+"()", err)
		}
		for _, occurrence := range doc.Occurrences(doc.Bindings[i]) {
			changes[method.URI] = append(changes[method.URI], protocol.TextEdit{Range: occurrence.Range, NewText: occurrence.Spelling(newName)})
		}
	}
	return changes, nil
}
