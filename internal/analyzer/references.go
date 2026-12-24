package analyzer

import (
	"context"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/Tusk-PHP/lsp/internal/framework/livewire"
	"github.com/Tusk-PHP/lsp/internal/indexing"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/scope"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/lexer"
	"github.com/Tusk-PHP/parser/token"
)

func (a *Analyzer) FindReferences(uri, source string, pos protocol.Position) []protocol.Location {
	return a.FindAllReferences(uri, source, pos, nil)
}

// FindAllReferences finds all occurrences of the symbol at the cursor across
// the workspace. readDocument is used to read file contents; if nil, falls back
// to reading from the index's stored file URIs via disk.
func (a *Analyzer) FindAllReferences(uri, source string, pos protocol.Position, readDocument func(string) string) []protocol.Location {
	return a.References(context.Background(), uri, source, pos, readDocument).Locations
}

// References is FindAllReferences with the sources the locations were found in.
// Once ctx is done the workspace scan stops taking files and References
// returns no locations.
func (a *Analyzer) References(ctx context.Context, uri, source string, pos protocol.Position, readDocument func(string) string) References {
	r := a.engine.ResolverFor(uri, source)
	doc := sourcectx.IndexedDocument(a.index, uri, source)
	if a.wordpressHooks != nil {
		if refs, ok := a.wordpressHookReferences(doc.At(pos)); ok {
			return refs
		}
	}
	name := doc.NameAt(pos)
	if name == nil || name.SymbolText == "" {
		return References{}
	}
	if a.mayBeLocalVariable(name) {
		if refs := a.findVariableReferences(uri, source, pos, name.SymbolText); refs.Locations != nil {
			return refs
		}
	}
	sym := a.resolveSymbolAt(r, name, source)
	if sym == nil || symbols.IsBuiltin(sym) {
		return References{}
	}
	return a.symbolReferences(ctx, r, sym, readDocument, uri, source)
}

// symbolReferences are the references to sym, its declarations and the places
// a framework's configuration names it included. uri and source are as for
// findSymbolOccurrences.
func (a *Analyzer) symbolReferences(ctx context.Context, r *resolve.Resolver, sym *symbols.Symbol, readDocument func(string) string, uri, source string) References {
	refs := a.findMemberOccurrences(ctx, r, sym, readDocument, uri, source)
	if ctx.Err() != nil {
		return References{}
	}
	refs.declarations = append(refs.declarations, refs.request.inSource(a.declarationsAmong(refs.Locations, sym))...)
	refs.Locations = append(refs.Locations, a.diMentions(sym)...)
	refs.Locations = append(refs.Locations, a.drupalHookImplementations(sym)...)
	return refs
}

// resolveSymbolAtCursor resolves the word at cursor to a Symbol, handling
// member access chains, use imports, and namespace resolution.
func (a *Analyzer) resolveSymbolAt(r *resolve.Resolver, ctx *sourcectx.NameContext, source string) *symbols.Symbol {
	if ctx == nil || ctx.SymbolText == "" {
		return nil
	}
	if ctx.Callback != nil {
		_, method := callbackMethod(r, ctx)
		return method
	}
	word, file, pos := ctx.SymbolText, ctx.File, ctx.Position
	if file != nil {
		if owner, trait, method, ok := file.TraitRuleMethodAt(pos.Line, pos.Character); ok {
			if trait != "" {
				trait = r.ResolveClassName(trait, file)
			}
			return r.Index.TraitRuleMethod(owner, trait, method)
		}
	}

	// Check for member access context (->method or ::method).
	// W1 guard: if we're in an access chain but can't resolve the receiver or
	// the member, return nil — do not fall through to name-based lookups that
	// would match unrelated symbols across the project.
	if ctx.AccessKind != sourcectx.AccessNone {
		owner := ctx.ReceiverType(r, source)
		if owner.BaseFQN() == "" {
			return nil
		}
		return r.AccessedMemberOn(owner, word, ctx.MemberAccess())
	}
	if ctx.FunctionCall {
		return r.CalledFunction(word, file.NamespaceAt(pos.Line, pos.Character))
	}

	if constant, ok := ctx.Constant(r); ok {
		return constant
	}

	if member := r.Index.MemberDeclaredAt(ctx.URI, pos, word); member != nil {
		return member
	}

	// Check if it's a class property declaration ($name on a property line)
	if strings.HasPrefix(word, "$") {
		bare := strings.TrimPrefix(word, "$")
		classFQN := resolve.FindEnclosingClass(file, pos)
		if classFQN != "" {
			if sym := r.Index.Lookup(classFQN + "::" + word); sym != nil {
				return sym
			}
			if sym := r.Index.Lookup(classFQN + "::" + bare); sym != nil && sym.Kind == symbols.KindProperty {
				return sym
			}
		}
	}

	// Check if we're on a member declaration inside the enclosing type.
	if ctx.EnclosingFQN != "" && !ctx.NamesClass() {
		if sym := r.Index.Lookup(ctx.EnclosingFQN + "::" + word); sym != nil {
			return sym
		}
		if strings.HasPrefix(word, "$") {
			if sym := r.Index.Lookup(ctx.EnclosingFQN + "::" + strings.TrimPrefix(word, "$")); sym != nil {
				return sym
			}
		} else if alias := traitAliasIn(r, ctx.EnclosingFQN, word); alias != nil {
			return alias
		}
	}

	return ctx.StandaloneSymbol(r)
}

func traitAliasIn(r *resolve.Resolver, classFQN, name string) *symbols.Symbol {
	for _, member := range r.Index.TraitMembers(classFQN) {
		if member.AliasOf() != nil && token.EqualFold(member.Name, name) {
			return member
		}
	}
	return nil
}

// findVariableReferences finds all occurrences of a variable within its enclosing function scope.
func (a *Analyzer) findVariableReferences(uri, source string, pos protocol.Position, varName string) References {
	doc := scope.Collect(source)
	binding := doc.BindingAt(pos)
	if binding == nil || binding.Name != varName {
		return References{}
	}
	var locs []protocol.Location
	for _, occurrence := range doc.Occurrences(binding) {
		locs = append(locs, protocol.Location{URI: uri, Range: occurrence.Range})
	}
	declaration := protocol.Location{URI: uri, Range: bindingRoot(binding).Decl}
	return References{Locations: locs, declarations: []protocol.Location{declaration}}
}

// declarationsAmong returns where, in the files of locs, sym and the members
// of its family are declared: also a declaration the index doesn't resolve
// their name to, such as a second one of a function in a function_exists().
func (a *Analyzer) declarationsAmong(locs []protocol.Location, sym *symbols.Symbol) []protocol.Location {
	target := a.referenceTargetOf(sym)
	declarations := target.declarations()
	seen := map[string]bool{}
	for _, loc := range locs {
		if seen[loc.URI] {
			continue
		}
		seen[loc.URI] = true
		for _, declared := range a.index.GetFileSymbols(loc.URI) {
			if token.EqualFold(declared.Name, sym.Name) && declared.AliasOf() == nil && target.is(declared) {
				declarations = append(declarations, protocol.Location{URI: loc.URI, Range: declared.Range})
			}
		}
	}
	return declarations
}

// findSymbolOccurrences finds the references to sym, and to the members of
// its family (symbols.MemberFamily), in every indexed file and in the PHP of
// templates, their declarations included.
//
// uri and source are the document the request came from. When it's a template,
// source is its virtual PHP and its locations are positions in that PHP, which
// the caller maps back; locations in other templates are mapped here. When
// it's the class a view starts with, all of that view's are places in it.
//
// Once ctx is done it stops taking files and returns what it found so far:
// the caller checks ctx before using the result.
func (a *Analyzer) findSymbolOccurrences(ctx context.Context, r *resolve.Resolver, sym *symbols.Symbol, readDocument func(string) string, uri, source string) References {
	target := a.referenceTargetOf(sym)
	refs := a.targetOccurrences(ctx, r, target, readDocument, uri, source)
	if target.written != "" {
		a.joinAliased(ctx, r, target, &refs, readDocument, uri, source)
	}
	return refs
}

func (a *Analyzer) targetOccurrences(ctx context.Context, r *resolve.Resolver, target referenceTarget, readDocument func(string) string, uri, source string) References {
	request := a.templateRequest(uri, source, readDocument)
	locs := target.declarations()
	sources := make(map[string]string)
	docs := make(map[string]*sourcectx.Document)
	uses := memberUses{}
	uris := slices.DeleteFunc(a.index.GetAllFileURIs(), func(u string) bool { return strings.HasPrefix(u, "builtin://") })
	if target.livewire != nil && target.livewire.Unnamed() {
		uris = []string{target.sym.URI}
	}
	for i, found := range a.occurrencesInFiles(ctx, r, uris, target, readDocument) {
		locs = append(locs, uses.add(uris[i], found.uses)...)
		if len(found.locs) > 0 {
			locs = append(locs, found.locs...)
			if !indexing.IsBlade(found.locs[0].URI) {
				// The class of a view isn't all of its text.
				sources[found.locs[0].URI] = found.source
			}
			docs[found.locs[0].URI] = found.doc
		}
	}
	locs = append(request.inSource(locs), a.templateOccurrences(ctx, r, target, readDocument, request.uri, source, uses)...)
	return References{Locations: deduplicateLocations(locs), Sources: sources, docs: docs, request: request, uses: uses}
}

// References are the locations found for a symbol, with the source each
// file's locations were found in, so a caller can convert their columns
// without reading the files again.
type References struct {
	Locations []protocol.Location
	Sources   map[string]string
	// docs are the parsed Sources, for a caller that reads them further.
	docs map[string]*sourcectx.Document
	// declarations are the Locations that declare the symbol, or where a
	// variable is first bound.
	declarations []protocol.Location
	// uses are the Locations that name a member other than as PHP does, or
	// spell it another way.
	uses memberUses
	// linked are the Locations that declare a member named after the symbol
	// (see livewire.Linked) that is the same one.
	linked []protocol.Location
	// aliased are the Locations that name a class by an alias of it.
	aliased []protocol.Location
	// request is set when the request was made on a view's virtual PHP.
	request templateRequest
}

// Uses are the Locations that don't declare the symbol.
func (r References) Uses() []protocol.Location {
	return slices.DeleteFunc(slices.Clone(r.Locations), func(loc protocol.Location) bool {
		return slices.Contains(r.declarations, loc)
	})
}

// fileOccurrences are the locations of a symbol found in one file, with
// the file's source.
type fileOccurrences struct {
	locs   []protocol.Location
	uses   []livewire.Use
	source string
	doc    *sourcectx.Document
}

// occurrencesInFiles finds target's occurrences in each file of uris. Each
// file is read, filtered and checked on its own, so they run on one worker
// per CPU, each with its own fork of r and lexing
// into one buffer: most files the word filter lets through don't mention
// target, and their tokens aren't kept. Once ctx is done the workers stop
// taking files.
func (a *Analyzer) occurrencesInFiles(ctx context.Context, r *resolve.Resolver, uris []string, target referenceTarget, readDocument func(string) string) []fileOccurrences {
	found := make([]fileOccurrences, len(uris))
	next := atomic.Int64{}
	var wg sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), len(uris)) {
		wg.Go(func() {
			r := r.Fork()
			var buf []lexer.Token
			for i := int(next.Add(1) - 1); i < len(uris) && ctx.Err() == nil; i = int(next.Add(1) - 1) {
				src := a.sourceOf(uris[i], target.sym, readDocument)
				if !mayMention(src, target.sym) {
					continue
				}
				src = indexedText(uris[i], src)
				if target.livewire != nil && a.livewireViews.NamesItsMembers(uris[i]) {
					found[i].uses = a.livewireViews.PHPUses(src, *target.livewire)
				}
				if buf = lexer.AppendLexSource(buf[:0], src, token.Latest); !mentionedIn(src, buf, target.sym) {
					continue
				}
				doc := sourcectx.NewDocument(uris[i], src, a.index.GrammarOf(uris[i]))
				// What a framework says about a file goes by where it is.
				back := r.InFile(uris[i], src)
				found[i].locs, found[i].source, found[i].doc = locationsIn(uris[i], a.occurrencesInDocument(r, target, doc, src)), src, doc
				back()
			}
		})
	}
	wg.Wait()
	return found
}

// sourceOf is the open document's text, else the index's source unless the
// word filter rules the file out.
func (a *Analyzer) sourceOf(uri string, sym *symbols.Symbol, readDocument func(string) string) string {
	if readDocument != nil {
		if src := readDocument(uri); src != "" {
			return src
		}
	}
	// The index keeps every file's source but a vendor file's, which it
	// reads from disk: only when the file's word filter may hold the name.
	if !a.index.MayMention(uri, strings.TrimPrefix(sym.Name, "$")) {
		return ""
	}
	return a.index.GetFileSource(uri)
}

func mayMention(src string, sym *symbols.Symbol) bool {
	name := strings.TrimPrefix(sym.Name, "$")
	if name == "" {
		return false
	}
	fold := foldsCase(sym.Kind)
	first := name[:1]
	if fold {
		first = firstByteCases(name)
	}
	for offset := 0; ; {
		i := strings.IndexAny(src[offset:], first)
		if i < 0 {
			return false
		}
		start, end := offset+i, offset+i+len(name)
		offset = start + 1
		if end > len(src) {
			return false
		}
		if word := src[start:end]; word != name && (!fold || !token.EqualFold(word, name)) {
			continue
		}
		if (start == 0 || !continuesName(src[start-1]) && (src[start-1] != '$' || sym.Kind == symbols.KindProperty)) &&
			(end == len(src) || !continuesName(src[end])) {
			return true
		}
	}
}

const asciiLetterCases = "aAbBcCdDeEfFgGhHiIjJkKlLmMnNoOpPqQrRsStTuUvVwWxXyYzZ"

func firstByteCases(name string) string {
	lower := name[0] | 0x20
	if lower < 'a' || lower > 'z' {
		return name[:1]
	}
	i := int(lower-'a') * 2
	return asciiLetterCases[i : i+2]
}

func continuesName(ch byte) bool {
	return ch != '\\' && resolve.IsWordChar(ch)
}

func foldsCase(kind symbols.SymbolKind) bool {
	switch kind {
	case symbols.KindFunction, symbols.KindMethod, symbols.KindClass, symbols.KindInterface, symbols.KindTrait, symbols.KindEnum:
		return true
	}
	return false
}

func locationsIn(uri string, ranges []protocol.Range) []protocol.Location {
	locs := make([]protocol.Location, len(ranges))
	for i, r := range ranges {
		locs[i] = protocol.Location{URI: uri, Range: r}
	}
	return locs
}

// templateOccurrences finds target in the PHP of templates. uri is empty
// unless the request was made on that template's virtual PHP, source.
func (a *Analyzer) templateOccurrences(ctx context.Context, r *resolve.Resolver, target referenceTarget, readDocument func(string) string, uri, source string, uses memberUses) []protocol.Location {
	templates := a.index.TemplateFileURIs()
	if uri != "" {
		locs := locationsIn(uri, a.occurrencesIn(r, target, uri, source))
		templates = slices.DeleteFunc(templates, func(t string) bool { return t == uri })
		return append(locs, a.otherTemplateOccurrences(ctx, r, target, readDocument, templates, uses)...)
	}
	return a.otherTemplateOccurrences(ctx, r, target, readDocument, templates, uses)
}

func (a *Analyzer) otherTemplateOccurrences(ctx context.Context, r *resolve.Resolver, target referenceTarget, readDocument func(string) string, templates []string, uses memberUses) []protocol.Location {
	var locs []protocol.Location
	for _, t := range templates {
		if ctx.Err() != nil {
			return locs
		}
		src := a.textOf(t, readDocument)
		mentioned := mayMention(src, target.sym)
		if m := target.livewire; m != nil {
			if !mentioned && !m.MayUse(src) {
				continue
			}
			locs = append(locs, uses.add(t, a.livewireViews.Uses(t, src, *m))...)
			mentioned = mentioned && (!m.Unnamed() || a.livewireViews.RendersFor(t, *m))
		}
		if mentioned {
			locs = append(locs, locationsIn(t, a.occurrencesInView(r, target, t, src))...)
		}
	}
	return locs
}
