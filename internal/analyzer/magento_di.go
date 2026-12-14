package analyzer

import (
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// diMentions are the places a Magento project's di.xml files name a class:
// a <preference>, a <type>, a <plugin> or a virtual type built on it, or an
// object argument. A plugin is only wired there, so without them its
// references would be its declaration alone. They are references only:
// rename leaves di.xml alone, since a mention spells the class's full name.
func (a *Analyzer) diMentions(sym *symbols.Symbol) []protocol.Location {
	if !sym.Kind.IsClassLike() {
		return nil
	}
	mentions := a.container.MagentoDI().Mentions(sym.FQN)
	if len(mentions) == 0 {
		return nil
	}
	locs := make([]protocol.Location, len(mentions))
	for i, m := range mentions {
		locs[i] = protocol.Location{
			URI: symbols.PathToURI(m.Path),
			Range: protocol.Range{
				Start: protocol.Position{Line: m.Line, Character: m.Col},
				End:   protocol.Position{Line: m.Line, Character: m.Col + m.Len},
			},
		}
	}
	return locs
}
