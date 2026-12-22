package analyzer

import (
	frameworksymfony "github.com/Tusk-PHP/lsp/internal/framework/symfony"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

// SetTwigTypes gives go-to-definition what a Symfony project's Twig
// templates can read.
func (a *Analyzer) SetTwigTypes(types *frameworksymfony.TwigTypes) {
	a.twigTypes = types
}

// FindTwigDefinition answers go-to-definition in a Twig template: the
// property or method a member reads, or every place a variable gets its
// value. A variable Symfony itself provides, such as `app`, leads to its
// class.
func (a *Analyzer) FindTwigDefinition(uri, source string, pos protocol.Position) []protocol.Location {
	target, ok := a.twigTypes.TargetAt(a.engine.Resolver(), uri, source, pos)
	if !ok {
		return nil
	}
	found := target.Members
	if target.Variable && len(target.Sites) == 0 {
		for _, class := range target.Type.ClassNames() {
			found = append(found, a.index.Lookup(class))
		}
	}
	var locs []protocol.Location
	for _, sym := range found {
		if loc := symbolLocation(sym); loc != nil {
			locs = append(locs, *loc)
		}
	}
	for _, site := range target.Sites {
		locs = append(locs, protocol.Location{URI: site.URI, Range: site.Range})
	}
	return deduplicateLocations(locs)
}
