package analyzer

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/framework/laravel/blade"
	"github.com/Tusk-PHP/lsp/internal/framework/livewire"
	"github.com/Tusk-PHP/lsp/internal/indexing"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/resolve"
)

// A Blade view may declare the class of its Livewire component in the PHP it
// starts with. The index reads that PHP as it is in the view, so its ranges
// are places in the view, while the markup's PHP is found in the view's
// virtual PHP.

// SetViewPHP gives the analyzer the virtual PHP of a view with the variables
// it receives typed, `$this` among them.
func (a *Analyzer) SetViewPHP(compile func(uri, text string) *blade.Document) {
	a.viewPHP = compile
}

// declaresClass reports whether uri is a view the index has a class of.
func (a *Analyzer) declaresClass(uri string) bool {
	return indexing.IsBlade(uri) && len(a.index.GetFileSymbols(uri)) > 0
}

// compileView is the virtual PHP of a view, typed when it declares a class,
// whose members its markup uses through `$this`, or when a Livewire
// component's member is looked for.
func (a *Analyzer) compileView(uri, text string, livewire bool) *blade.Document {
	if a.viewPHP != nil && (livewire || a.declaresClass(uri)) {
		return a.viewPHP(uri, text)
	}
	return blade.Compile(text)
}

// indexedText is the part of a file's text the index reads: a view's class,
// or all of any other file.
func indexedText(uri, text string) string {
	if class, ok := livewire.ClassSource(text); ok && indexing.IsBlade(uri) {
		return class
	}
	return text
}

// textOf is the text of an open document, or else the file's.
func (a *Analyzer) textOf(uri string, readDocument func(string) string) string {
	if readDocument != nil {
		if text := readDocument(uri); text != "" {
			return text
		}
	}
	return a.readFileFromDisk(uri)
}

// templateRequest is a request made on a view's virtual PHP. The zero value
// is one made on any other source, a view's class included.
type templateRequest struct {
	uri string
	doc *blade.Document // nil unless the view declares a class
}

func (a *Analyzer) templateRequest(uri, source string, readDocument func(string) string) templateRequest {
	if !indexing.IsBlade(uri) {
		return templateRequest{}
	}
	if !a.declaresClass(uri) {
		return templateRequest{uri: uri}
	}
	text := a.textOf(uri, readDocument)
	if strings.HasPrefix(text, source) {
		return templateRequest{} // the PHP the view starts with
	}
	return templateRequest{uri: uri, doc: a.compileView(uri, text, false)}
}

// inSource moves locations in the request's view to its virtual PHP, where
// the answer is given. Those with no place in it are dropped.
func (t templateRequest) inSource(locs []protocol.Location) []protocol.Location {
	if t.doc == nil {
		return locs
	}
	out := make([]protocol.Location, 0, len(locs))
	for _, loc := range locs {
		if loc.URI == t.uri {
			rng, ok := t.rangeInSource(loc.Range)
			if !ok {
				continue
			}
			loc.Range = rng
		}
		out = append(out, loc)
	}
	return out
}

func (t templateRequest) rangeInSource(rng protocol.Range) (protocol.Range, bool) {
	sl, sc, startOK := t.doc.PHPPosition(rng.Start.Line, rng.Start.Character)
	el, ec, endOK := t.doc.PHPPosition(rng.End.Line, rng.End.Character)
	return protocol.Range{Start: protocol.Position{Line: sl, Character: sc}, End: protocol.Position{Line: el, Character: ec}}, startOK && endOK
}

// occurrencesInView finds target in the PHP of a view, as places in the view.
func (a *Analyzer) occurrencesInView(r *resolve.Resolver, target referenceTarget, uri, text string) []protocol.Range {
	doc := a.compileView(uri, text, target.livewire != nil)
	var ranges []protocol.Range
	for _, rng := range a.occurrencesIn(r, target, uri, doc.PHP) {
		sl, sc, el, ec, ok := doc.TemplateRange(rng.Start.Line, rng.Start.Character, rng.End.Line, rng.End.Character)
		if !ok || sl != el || ec-sc != rng.End.Character-rng.Start.Character {
			continue
		}
		ranges = append(ranges, protocol.Range{Start: protocol.Position{Line: sl, Character: sc}, End: protocol.Position{Line: el, Character: ec}})
	}
	return ranges
}

// occurrencesInClassView finds target in a view that declares a class: in
// the class, as the index reads it, and in the markup. The ranges are places
// in the request's source.
func (a *Analyzer) occurrencesInClassView(r *resolve.Resolver, target referenceTarget, req templateRequest, uri, text string) []protocol.Range {
	locs := locationsIn(uri, a.occurrencesIn(r, target, uri, indexedText(uri, text)))
	locs = append(locs, locationsIn(uri, a.occurrencesInView(r, target, uri, text))...)
	locs = req.inSource(deduplicateLocations(locs))
	ranges := make([]protocol.Range, len(locs))
	for i, loc := range locs {
		ranges[i] = loc.Range
	}
	return ranges
}
