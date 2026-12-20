package analyzer

import (
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/scope"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
)

// variableNamePattern is what a variable's name may be once edited, without
// its `$`: PHP's label rule, bytes 0x80 and up standing for any non-ASCII
// character.
const variableNamePattern = `[a-zA-Z_\x80-\uffff][a-zA-Z0-9_\x80-\uffff]*`

// LinkedEditingRanges returns the occurrences of the local variable or
// parameter at pos within its function, method, closure (its `use` list
// included) or arrow function, each without its `$`, so that editing one
// edits them all. It returns nil for anything else: `$this`, properties,
// variables at the top of a file (an included file can share them), and
// variables in a scope that reaches them by name (compact(), extract(), $$x),
// where renaming some occurrences could break the code.
func (a *Analyzer) LinkedEditingRanges(uri, source string, pos protocol.Position) *protocol.LinkedEditingRanges {
	doc := scope.Collect(source)
	binding := doc.BindingAt(pos)
	if binding == nil {
		return nil
	}
	occurrences := doc.Occurrences(binding)
	if !onBracedOccurrence(occurrences, pos) {
		// The cursor on `$name` is checked the way rename checks it; on the
		// name of `${name}`, which `source` reads as a bare identifier, the
		// binding scope found is what it names.
		ctx := sourcectx.IndexedDocument(a.index, uri, source).NameAt(pos)
		if ctx == nil || !a.mayBeLocalVariable(ctx) || binding.Name != ctx.SymbolText {
			return nil
		}
	}
	if !isPrepareRenameVariableBindingSupported(binding, binding.Name) || !linkableFamily(doc, binding) {
		return nil
	}
	ranges := make([]protocol.Range, 0, len(occurrences))
	for _, occurrence := range occurrences {
		rng := occurrence.Range
		if !occurrence.Braced {
			rng.Start.Character++ // the `$`
		}
		ranges = append(ranges, rng)
	}
	if len(ranges) == 0 {
		return nil
	}
	return &protocol.LinkedEditingRanges{Ranges: ranges, WordPattern: variableNamePattern}
}

// linkableFamily reports whether every binding that shares binding's
// occurrences lives in a function-like scope whose variables are all named
// in the source.
func linkableFamily(doc *scope.Document, binding *scope.Binding) bool {
	root := bindingRoot(binding)
	for _, candidate := range doc.Bindings {
		if bindingRoot(candidate) != root {
			continue
		}
		s := candidate.Scope
		if s == nil || s.Kind == scope.ScopeFile || s.AccessesVariablesByName {
			return false
		}
	}
	return true
}

func bindingRoot(b *scope.Binding) *scope.Binding {
	for b.Origin != nil {
		b = b.Origin
	}
	return b
}

// onBracedOccurrence reports whether pos is on one of occurrences written
// `${name}`.
func onBracedOccurrence(occurrences []scope.Occurrence, pos protocol.Position) bool {
	for _, occurrence := range occurrences {
		if occurrence.Braced && containsRange(occurrence.Range, protocol.Range{Start: pos, End: pos}) {
			return true
		}
	}
	return false
}
