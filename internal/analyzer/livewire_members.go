package analyzer

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/framework/laravel/blade"
	"github.com/Tusk-PHP/lsp/internal/framework/livewire"
	"github.com/Tusk-PHP/lsp/internal/indexing"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/token"
)

// A member of a Livewire component is named by its views (`wire:click="save"`,
// `{{ $count }}`), by the tags that render the component, by strings in its
// class, and by members named after it. Its references are all of these, and
// a rename changes them all, or says why it can't.

// memberUse is a place that spells a member in its own way.
type memberUse struct {
	livewire.Use
	// linked is set for the part of a name that is named after the member.
	linked *livewire.Linked
}

func (u memberUse) Write(name string) string {
	if u.linked != nil {
		return u.linked.Write(name)
	}
	return u.Use.Write(name)
}

// memberUses are the places found, by where they are.
type memberUses map[protocol.Location]memberUse

// add keeps the uses found in a file and returns where they are.
func (m memberUses) add(uri string, uses []livewire.Use) []protocol.Location {
	locs := make([]protocol.Location, len(uses))
	for i, u := range uses {
		locs[i] = protocol.Location{URI: uri, Range: u.Range}
		m[locs[i]] = memberUse{Use: u}
	}
	return locs
}

// livewireTargetOf is referenceTargetOf for a member of a Livewire component.
func (a *Analyzer) livewireTargetOf(sym *symbols.Symbol) referenceTarget {
	target := a.referenceTargetOf(sym)
	target.livewire = &livewire.Member{Symbol: sym, Family: target.family}
	return target
}

// writtenAs returns the member that code declares for sym: the method, for
// the property a `#[Computed]` one is read as. blocked says why sym can't be
// renamed with what is named after it, or is "".
func (a *Analyzer) writtenAs(sym *symbols.Symbol) (member *symbols.Symbol, blocked string) {
	if a.livewireViews.IsMember(sym) {
		sym, _, blocked = a.livewireViews.Links(sym)
	}
	return sym, blocked
}

// findMemberOccurrences is findSymbolOccurrences, with every other way a
// member of a Livewire component is named.
func (a *Analyzer) findMemberOccurrences(ctx context.Context, r *resolve.Resolver, sym *symbols.Symbol, readDocument func(string) string, uri, source string) References {
	if !a.livewireViews.IsMember(sym) {
		return a.findSymbolOccurrences(ctx, r, sym, readDocument, uri, source)
	}
	member, links, _ := a.livewireViews.Links(sym)
	target := a.livewireTargetOf(member)
	refs := a.targetOccurrences(ctx, r, target, readDocument, uri, source)
	for i := range links {
		link := &links[i]
		if link.Symbol.IsVirtual() {
			// The method's result, read under its name.
			refs.join(a.targetOccurrences(ctx, r, a.livewireTargetOf(link.Symbol), readDocument, uri, source))
			continue
		}
		linked := a.referenceTargetOf(link.Symbol)
		declared := linked.declarations()
		uris := []string{}
		for _, m := range slices.Concat(target.family, linked.family) {
			if !slices.Contains(uris, m.URI) {
				uris = append(uris, m.URI)
			}
		}
		found := locationsOf(a.occurrencesInFiles(ctx, r, uris, linked, readDocument))
		for _, loc := range refs.request.inSource(slices.Concat(declared, found)) {
			part := protocol.Location{URI: loc.URI, Range: link.Part(loc.Range)}
			if _, dup := refs.uses[part]; dup {
				continue
			}
			refs.uses[part] = memberUse{linked: link}
			refs.Locations = append(refs.Locations, part)
			if member.IsVirtual() && slices.Contains(declared, loc) {
				refs.linked = append(refs.linked, part)
				refs.declarations = append(refs.declarations, part)
			}
		}
	}
	return refs
}

func locationsOf(found []fileOccurrences) []protocol.Location {
	var locs []protocol.Location
	for _, f := range found {
		locs = append(locs, f.locs...)
	}
	return locs
}

// join adds the places other found.
func (r *References) join(other References) {
	r.Locations = deduplicateLocations(append(r.Locations, other.Locations...))
	for loc, use := range other.uses {
		r.uses[loc] = use
	}
	for uri, source := range other.Sources {
		r.Sources[uri], r.docs[uri] = source, other.docs[uri]
	}
}

// checkRename returns why the places found can't name sym newName, or nil: one
// may name something else, or would.
func (r References) checkRename(sym *symbols.Symbol, newName string) error {
	newName = strings.TrimPrefix(newName, "$")
	var first *protocol.Location
	why := ""
	for _, loc := range r.Locations {
		use := r.uses[loc]
		reason := cmp.Or(use.Unsure, use.Taken(newName))
		if reason != "" && (first == nil || cmp.Or(cmp.Compare(loc.URI, first.URI), comparePositions(loc.Range.Start, first.Range.Start)) < 0) {
			first, why = &loc, reason
		}
	}
	if first == nil {
		return nil
	}
	return cantRename(sym, fmt.Sprintf("%s (%s, line %d)", why, blade.ViewPath(first.URI), first.Range.Start.Line+1))
}

func cantRename(sym *symbols.Symbol, why string) error {
	name := sym.Name
	if sym.Kind == symbols.KindMethod {
		name += "()"
	}
	return fmt.Errorf("%s can't be renamed: %s", name, why)
}

// mountedParameterEdits renames a parameter of a component's mount() where a
// tag gives it: `<livewire:counter :count="1" />`.
func (a *Analyzer) mountedParameterEdits(ctx context.Context, method *symbols.Symbol, param, newName string, readDocument func(string) string) map[string][]protocol.TextEdit {
	if method.Kind != symbols.KindMethod || !strings.HasPrefix(token.FoldName(method.Name), "mount") || !a.livewireViews.IsMember(method) {
		return nil
	}
	m := livewire.Member{Symbol: method, Family: []*symbols.Symbol{method}, Parameter: strings.TrimPrefix(param, "$")}
	probe := &symbols.Symbol{Name: param, Kind: symbols.KindProperty}
	changes := map[string][]protocol.TextEdit{}
	for _, uri := range a.index.TemplateFileURIs() {
		if ctx.Err() != nil {
			return nil
		}
		if src := a.textOf(uri, readDocument); mayMention(src, probe) || m.MayUse(src) {
			for _, u := range a.livewireViews.Uses(uri, src, m) {
				changes[uri] = append(changes[uri], protocol.TextEdit{Range: u.Range, NewText: u.Write(strings.TrimPrefix(newName, "$"))})
			}
		}
	}
	return changes
}

// ViewMember is a member of a Livewire component named in one of its views.
// Requests on it are answered on the view's own text, as its places are.
type ViewMember struct {
	Symbol *symbols.Symbol
	Range  protocol.Range
	uri    string
}

// LivewireMemberAt returns the member of a component that the name at pos of
// a view is: in the markup, or in the PHP outside the class the view may
// start with.
func (a *Analyzer) LivewireMemberAt(uri, view string, pos protocol.Position) (ViewMember, bool) {
	if a.livewireViews == nil || !indexing.IsBlade(uri) {
		return ViewMember{}, false
	}
	if class, ok := livewire.ClassSource(view); ok && blade.NewLines(view).Offset(pos.Line, pos.Character) < len(class) {
		return ViewMember{}, false
	}
	if sym, at, ok := a.livewireViews.MemberAt(uri, view, pos); ok {
		return ViewMember{Symbol: sym, Range: at, uri: uri}, true
	}
	if class, _ := a.livewireViews.Component(uri); class == "" {
		return ViewMember{}, false
	}
	doc := a.compileView(uri, view, true)
	line, col, ok := doc.PHPPosition(pos.Line, pos.Character)
	if !ok {
		return ViewMember{}, false
	}
	at := protocol.Position{Line: line, Character: col}
	name := sourcectx.IndexedDocument(a.index, uri, doc.PHP).NameAt(at)
	if name == nil || a.mayBeLocalVariable(name) {
		return ViewMember{}, false
	}
	sym := a.resolveSymbolAt(a.engine.ResolverFor(uri, doc.PHP), name, doc.PHP)
	if !a.livewireViews.IsMember(sym) {
		return ViewMember{}, false
	}
	sl, sc, el, ec, ok := doc.TemplateRange(name.WordRange.Start.Line, name.WordRange.Start.Character, name.WordRange.End.Line, name.WordRange.End.Character)
	rng := protocol.Range{Start: protocol.Position{Line: sl, Character: sc}, End: protocol.Position{Line: el, Character: ec}}
	return ViewMember{Symbol: sym, Range: rng, uri: uri}, ok
}

// PrepareMemberRename is PrepareRename on a member a view names.
func (a *Analyzer) PrepareMemberRename(m ViewMember) *protocol.PrepareRenameResult {
	if member, _ := a.writtenAs(m.Symbol); !a.referenceTargetOf(member).renamable() {
		return nil
	}
	return &protocol.PrepareRenameResult{Range: m.Range, Placeholder: strings.TrimPrefix(m.Symbol.Name, "$")}
}

// RenameMember is Rename on a member a view names.
func (a *Analyzer) RenameMember(ctx context.Context, m ViewMember, newName string, readDocument func(string) string) (*protocol.WorkspaceEdit, error) {
	edit, err := a.renameSymbol(ctx, a.engine.Resolver(), m.Symbol, strings.TrimPrefix(newName, "$"), readDocument, "", "")
	if ctx.Err() != nil {
		return nil, nil
	}
	return edit, err
}

// MemberReferences is References on a member a view names.
func (a *Analyzer) MemberReferences(ctx context.Context, m ViewMember, readDocument func(string) string) References {
	return a.symbolReferences(ctx, a.engine.Resolver(), m.Symbol, readDocument, "", "")
}

// MemberHighlights is DocumentHighlights on a member a view names.
func (a *Analyzer) MemberHighlights(m ViewMember, view string, pos protocol.Position) []protocol.DocumentHighlight {
	return a.memberHighlights(a.engine.Resolver(), m.Symbol, m.uri, view, pos)
}

// memberHighlights highlights a member of a Livewire component in one file,
// where its references there are.
func (a *Analyzer) memberHighlights(r *resolve.Resolver, sym *symbols.Symbol, uri, text string, pos protocol.Position) []protocol.DocumentHighlight {
	member, links, _ := a.livewireViews.Links(sym)
	target := a.livewireTargetOf(member)
	var ranges, decls []protocol.Range
	find := func(target referenceTarget) []protocol.Range {
		if indexing.IsBlade(uri) {
			found := a.occurrencesInView(r, target, uri, text)
			if a.declaresClass(uri) {
				found = append(found, a.occurrencesIn(r, target, uri, indexedText(uri, text))...)
			}
			return found
		}
		return a.occurrencesIn(r, target, uri, text)
	}
	use := func(uses []livewire.Use) {
		for _, u := range uses {
			ranges = append(ranges, u.Range)
		}
	}
	ranges = append(ranges, find(target)...)
	decls = append(decls, target.declarationsIn(uri)...)
	if indexing.IsBlade(uri) {
		use(a.livewireViews.Uses(uri, text, *target.livewire))
	}
	if a.livewireViews.NamesItsMembers(uri) {
		use(a.livewireViews.PHPUses(indexedText(uri, text), *target.livewire))
	}
	for _, link := range links {
		linked := a.livewireTargetOf(link.Symbol)
		for _, rng := range find(linked) {
			ranges = append(ranges, link.Part(rng))
		}
		if member.IsVirtual() {
			for _, rng := range linked.declarationsIn(uri) {
				decls = append(decls, link.Part(rng))
			}
		}
	}
	highlights := make([]protocol.DocumentHighlight, 0, len(ranges))
	for _, rng := range ranges {
		highlights = append(highlights, protocol.DocumentHighlight{Range: rng, Kind: highlightKind(rng, decls, pos)})
	}
	return deduplicateHighlights(highlights)
}
