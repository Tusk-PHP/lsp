package analyzer

import (
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

// serviceLocation is where the service id is registered, or nil.
func (a *Analyzer) serviceLocation(id string) *protocol.Location {
	if binding := a.container.LookupBinding(id); binding != nil && binding.DefinitionURI != "" {
		return &protocol.Location{URI: binding.DefinitionURI, Range: binding.Definition}
	}
	return nil
}
