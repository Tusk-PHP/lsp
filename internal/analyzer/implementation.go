package analyzer

import (
	frameworksymfony "github.com/Tusk-PHP/lsp/internal/framework/symfony"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func (a *Analyzer) FindImplementation(uri, source string, pos protocol.Position) []protocol.Location {
	r := a.engine.ResolverFor(uri, source)
	ctx := sourcectx.Analyze(a.index, uri, source, pos)
	if ctx == nil || ctx.SymbolText == "" {
		return nil
	}

	sym := a.resolveSymbolAt(r, ctx.Name(), source)
	if sym == nil {
		return nil
	}

	switch sym.Kind {
	case symbols.KindInterface:
		return append(a.findTypeImplementations(sym), a.messageHandlerLocations(sym)...)
	case symbols.KindClass:
		if sym.IsAbstract() {
			return append(a.findAbstractClassImplementations(sym), a.messageHandlerLocations(sym)...)
		}
		return a.messageHandlerLocations(sym)
	case symbols.KindMethod:
		parent := a.index.Lookup(sym.ParentFQN)
		if parent == nil {
			return nil
		}
		switch {
		case parent.Kind == symbols.KindInterface:
			return a.findMemberImplementations(r, sym, a.index.GetImplementors(parent.FQN))
		case parent.Kind == symbols.KindClass && parent.IsAbstract() && sym.IsAbstract():
			return a.findMemberImplementations(r, sym, a.index.GetDescendants(parent.FQN))
		}
	}

	return nil
}

// messageHandlerLocations are the Messenger handlers a message of class or
// interface sym is sent to.
func (a *Analyzer) messageHandlerLocations(sym *symbols.Symbol) []protocol.Location {
	handlers := a.symfonyHandlers.For(a.index, sym.FQN, a.configuredHandlers())
	if len(handlers) == 0 {
		return nil
	}
	locs := make([]protocol.Location, 0, len(handlers))
	for _, h := range handlers {
		locs = append(locs, protocol.Location{URI: h.URI, Range: h.Range})
	}
	return locs
}

func (a *Analyzer) configuredHandlers() []frameworksymfony.ConfiguredHandler {
	tags, _ := a.container.MessageHandlerTags()
	return tags
}

func (a *Analyzer) findTypeImplementations(sym *symbols.Symbol) []protocol.Location {
	return a.classSymbolsToLocations(a.index.GetImplementors(sym.FQN), true)
}

func (a *Analyzer) findAbstractClassImplementations(sym *symbols.Symbol) []protocol.Location {
	return a.classSymbolsToLocations(a.index.GetDescendants(sym.FQN), true)
}

func (a *Analyzer) findMemberImplementations(r *resolve.Resolver, sym *symbols.Symbol, owners []*symbols.Symbol) []protocol.Location {
	var locs []protocol.Location
	for _, owner := range owners {
		if owner == nil || (owner.Kind != symbols.KindClass && owner.Kind != symbols.KindEnum) || owner.IsAbstract() {
			continue
		}
		member := r.FindMember(owner.FQN, sym.Name)
		if member == nil || member.IsAbstract() {
			continue
		}
		if loc := symbolLocation(member); loc != nil {
			locs = append(locs, *loc)
		}
	}
	return deduplicateLocations(locs)
}

func (a *Analyzer) classSymbolsToLocations(classes []*symbols.Symbol, concreteOnly bool) []protocol.Location {
	var locs []protocol.Location
	for _, classSym := range classes {
		if classSym == nil || (classSym.Kind != symbols.KindClass && classSym.Kind != symbols.KindEnum) {
			continue
		}
		if concreteOnly && classSym.IsAbstract() {
			continue
		}
		if loc := symbolLocation(classSym); loc != nil {
			locs = append(locs, *loc)
		}
	}
	return deduplicateLocations(locs)
}
