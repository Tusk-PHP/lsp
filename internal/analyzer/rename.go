package analyzer

import (
	"context"
	"slices"
	"strings"

	frameworklaravel "github.com/Tusk-PHP/lsp/internal/framework/laravel"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/scope"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// PrepareRename checks if the symbol at the cursor can be renamed and returns
// the range and current name as a placeholder.
func (a *Analyzer) PrepareRename(uri, source string, pos protocol.Position) *protocol.PrepareRenameResult {
	r := a.engine.ResolverFor(uri, source)
	ctx := sourcectx.Analyze(a.index, uri, source, pos)
	if ctx == nil {
		return nil
	}
	word, wordRange := ctx.SymbolText, ctx.WordRange
	if word == "" || word == "$this" {
		return nil
	}

	file := ctx.File

	if a.mayBeLocalVariable(ctx.Name()) {
		binding := scope.Collect(source).BindingAt(pos)
		if isPrepareRenameVariableBindingSupported(binding, word) {
			return &protocol.PrepareRenameResult{Range: wordRange, Placeholder: word}
		}
		if binding != nil && binding.Implicit {
			return nil // nor is it a property of the same name
		}
	}
	if ctx.SymbolKind == sourcectx.ContextSymbolIdentifier {
		if binding, occurrence, ok := bracedVariableAt(scope.Collect(source), pos); ok {
			if !isPrepareRenameVariableBindingSupported(binding, binding.Name) {
				return nil
			}
			return &protocol.PrepareRenameResult{Range: occurrence.Range, Placeholder: strings.TrimPrefix(binding.Name, "$")}
		}
	}

	sym := a.resolveSymbolAt(r, ctx.Name(), source)

	if sym != nil && (!a.renamable(sym) || a.namesAlias(ctx.Name(), sym)) {
		return nil
	}

	// If resolved as a known symbol, allow rename
	if sym != nil {
		// For properties, show the placeholder with the appropriate form
		placeholder := word
		if sym.Kind == symbols.KindProperty && !strings.HasPrefix(word, "$") {
			// Cursor is on ->prop access, show just the bare name
			placeholder = strings.TrimPrefix(sym.Name, "$")
		}
		return &protocol.PrepareRenameResult{Range: wordRange, Placeholder: placeholder}
	}

	if strings.HasPrefix(word, "$") {
		return nil
	}

	// Check for member access context (method/property on -> or ::).
	// If we reach here with an access kind set, the receiver was unresolvable;
	// return nil rather than allowing a rename that could affect wrong symbols.
	if ctx.AccessKind != sourcectx.AccessNone || ctx.FunctionCall {
		return nil
	}
	if _, constant := ctx.Constant(r); constant {
		return nil // nor is it a class or function of the same name
	}

	// Allow rename for identifiers declared in the current file's AST
	if file != nil {
		for _, cls := range file.Classes {
			if cls.Name == word {
				return &protocol.PrepareRenameResult{Range: wordRange, Placeholder: word}
			}
			for _, m := range cls.Methods {
				if m.Name == word {
					return &protocol.PrepareRenameResult{Range: wordRange, Placeholder: word}
				}
			}
		}
		for _, fn := range file.Functions {
			if fn.Name == word {
				return &protocol.PrepareRenameResult{Range: wordRange, Placeholder: word}
			}
		}
		for _, iface := range file.Interfaces {
			if iface.Name == word {
				return &protocol.PrepareRenameResult{Range: wordRange, Placeholder: word}
			}
		}
		for _, en := range file.Enums {
			if en.Name == word {
				return &protocol.PrepareRenameResult{Range: wordRange, Placeholder: word}
			}
		}
	}

	return nil
}

func isPrepareRenameVariableBindingSupported(binding *scope.Binding, word string) bool {
	if binding == nil || binding.Name != word || binding.Implicit {
		return false
	}
	switch binding.Kind {
	case scope.BindingVariable,
		scope.BindingParameter,
		scope.BindingForeachKey,
		scope.BindingForeachValue,
		scope.BindingCatch,
		scope.BindingDestructure,
		scope.BindingClosureUse:
		return true
	default:
		return false
	}
}

// bracedVariableAt returns the variable whose occurrence at pos is written
// `${name}`, and that occurrence (its range is the name, without `$`).
// `source` reads such a name as a bare identifier, so a caller looks here
// before taking it for a constant or a function.
func bracedVariableAt(doc *scope.Document, pos protocol.Position) (*scope.Binding, scope.Occurrence, bool) {
	binding := doc.BindingAt(pos)
	if binding == nil {
		return nil, scope.Occurrence{}, false
	}
	for _, occurrence := range doc.Occurrences(binding) {
		if occurrence.Braced && containsRange(occurrence.Range, protocol.Range{Start: pos, End: pos}) {
			return binding, occurrence, true
		}
	}
	return nil, scope.Occurrence{}, false
}

// Rename performs a rename of the symbol at the given position.
// readDocument is used to read file contents for files not open in the editor.
// Without a symbol there to rename it returns neither an edit nor an error; an
// error says, for the user to read, why the symbol can't take newName.
// Once ctx is done the workspace scan stops taking files and Rename returns nil.
func (a *Analyzer) Rename(ctx context.Context, uri, source string, pos protocol.Position, newName string, readDocument func(string) string) (*protocol.WorkspaceEdit, error) {
	edit, err := a.rename(ctx, uri, source, pos, newName, readDocument)
	if ctx.Err() != nil {
		return nil, nil
	}
	return edit, err
}

func (a *Analyzer) rename(ctx context.Context, uri, source string, pos protocol.Position, newName string, readDocument func(string) string) (*protocol.WorkspaceEdit, error) {
	r := a.engine.ResolverFor(uri, source)
	at := sourcectx.Analyze(a.index, uri, source, pos)
	if at == nil {
		return nil, nil
	}
	word := at.SymbolText
	if word == "" || word == "$this" {
		return nil, nil
	}

	if a.mayBeLocalVariable(at.Name()) {
		doc := scope.Collect(source)
		if edit, err := a.renameVariable(ctx, uri, source, doc, pos, word, newName, readDocument); edit != nil || err != nil {
			return edit, err
		}
		if binding := doc.BindingAt(pos); binding != nil && binding.Implicit {
			return nil, nil // nor is it a property of the same name
		}
	}
	if at.SymbolKind == sourcectx.ContextSymbolIdentifier {
		doc := scope.Collect(source)
		if binding, _, ok := bracedVariableAt(doc, pos); ok {
			if !isPrepareRenameVariableBindingSupported(binding, binding.Name) {
				return nil, nil
			}
			return a.renameVariable(ctx, uri, source, doc, pos, binding.Name, newName, readDocument)
		}
	}

	sym := a.resolveSymbolAt(r, at.Name(), source)
	if sym != nil && !a.namesAlias(at.Name(), sym) {
		return a.renameSymbol(ctx, r, sym, newName, readDocument, uri, source)
	}

	return nil, nil
}

// renameVariable renames a variable within its enclosing function scope, and
// a function's or method's parameter in the named arguments that pass it and in
// the methods that share it (parameterSharers).
func (a *Analyzer) renameVariable(ctx context.Context, uri, source string, doc *scope.Document, pos protocol.Position, oldName, newName string, readDocument func(string) string) (*protocol.WorkspaceEdit, error) {
	binding := doc.BindingAt(pos)
	if binding == nil || binding.Name != oldName || binding.Implicit {
		return nil, nil
	}
	if err := checkVariableName(newName); err != nil {
		return nil, err
	}
	if err := checkVariableIsFree(doc, binding, newName); err != nil {
		return nil, err
	}
	if !strings.HasPrefix(newName, "$") {
		newName = "$" + newName
	}

	var edits []protocol.TextEdit
	for _, occurrence := range doc.Occurrences(binding) {
		edits = append(edits, protocol.TextEdit{Range: occurrence.Range, NewText: occurrence.Spelling(newName)})
	}

	if len(edits) == 0 {
		return nil, nil
	}
	changes := map[string][]protocol.TextEdit{uri: edits}
	if owner := a.parameterOwner(uri, binding); owner != nil {
		sharers := a.parameterSharers(owner, oldName)
		shared, err := a.sharedParameterEdits(sharers[1:], oldName, newName, func(u string) string {
			if u == uri {
				return source
			}
			return indexedText(u, a.projectSource(u, readDocument))
		})
		if err != nil {
			return nil, err
		}
		mergeEdits(changes, shared)
		mergeEdits(changes, a.namedArgumentEdits(ctx, sharers, oldName, newName, readDocument, uri, source))
		for _, method := range sharers {
			mergeEdits(changes, a.mountedParameterEdits(ctx, method, oldName, newName, readDocument))
		}
	}
	return &protocol.WorkspaceEdit{Changes: changes}, nil
}

// renameSymbol renames a class, method, property, function, interface, enum, or trait
// across the entire workspace by finding all occurrences and generating TextEdits.
func (a *Analyzer) renameSymbol(ctx context.Context, r *resolve.Resolver, sym *symbols.Symbol, newName string, readDocument func(string) string, uri, source string) (*protocol.WorkspaceEdit, error) {
	member, blocked := a.writtenAs(sym)
	if !a.renamable(member) {
		return nil, nil
	}
	if blocked != "" {
		return nil, cantRename(sym, blocked)
	}
	if member != sym {
		sym, newName = member, strings.TrimPrefix(newName, "$")
	}
	if err := a.checkSymbolName(sym, newName, uri, source); err != nil {
		return nil, err
	}
	refs := a.findMemberOccurrences(ctx, r, sym, readDocument, uri, source)
	members := []*symbols.Symbol{sym}
	if other := frameworklaravel.ModelCounterpart(a.index, sym); other != nil {
		if err := a.checkCounterpart(sym, other, newName, uri, source); err != nil {
			return nil, err
		}
		refs.join(a.findMemberOccurrences(ctx, r, other, readDocument, uri, source))
		members = append(members, other)
	}
	unnamed := a.unnamedIn(refs.Locations, members...)
	// An alias keeps its name.
	locs := slices.DeleteFunc(refs.Locations, func(loc protocol.Location) bool { return slices.Contains(refs.aliased, loc) || unnamed(loc) })
	if len(locs) == 0 {
		return nil, nil
	}
	if err := refs.checkRename(sym, newName); err != nil {
		return nil, err
	}

	// Determine the replacement text based on what each location represents
	isProperty := slices.ContainsFunc(members, func(m *symbols.Symbol) bool { return m.Kind == symbols.KindProperty })
	bareName := strings.TrimPrefix(sym.Name, "$")
	newBare := strings.TrimPrefix(newName, "$")

	changes := make(map[string][]protocol.TextEdit)
	for _, loc := range locs {
		replaceText := newName
		if isProperty {
			// Check if this location is a $prop declaration or ->prop access
			locLen := loc.Range.End.Character - loc.Range.Start.Character
			if locLen == len(bareName) {
				// Access form (->prop) — use bare name
				replaceText = newBare
			} else {
				// Declaration form ($prop) — use $name
				if !strings.HasPrefix(newName, "$") {
					replaceText = "$" + newName
				}
			}
		}
		if use, ok := refs.uses[loc]; ok {
			replaceText = use.Write(newBare)
		}
		changes[loc.URI] = append(changes[loc.URI], protocol.TextEdit{
			Range:   loc.Range,
			NewText: replaceText,
		})
	}
	if ctor := a.promotedParameterOwner(sym, uri, source); ctor != nil {
		mergeEdits(changes, a.namedArgumentEdits(ctx, []*symbols.Symbol{ctor}, sym.Name, newName, readDocument, uri, source))
	}

	return &protocol.WorkspaceEdit{Changes: changes}, nil
}
