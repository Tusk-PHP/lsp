package mcpserver

import (
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

// SymfonyRouteRecord is a single Symfony route entry returned by the MCP tools.
type SymfonyRouteRecord struct {
	Name      string         `json:"name"`
	Path      string         `json:"path,omitempty"`
	URI       string         `json:"uri,omitempty"`
	DeclRange protocol.Range `json:"declRange"`
}

type SymfonyRoutesOutput struct {
	Routes []SymfonyRouteRecord `json:"routes"`
}

type SymfonyRouteInput struct {
	Name string `json:"name" jsonschema:"Symfony route name"`
}

func (s *Service) symfonyRoutes() []SymfonyRouteRecord {
	ws := s.runtime().Workspace
	routes := ws.SymfonyRoutes
	out := make([]SymfonyRouteRecord, 0, len(routes))
	for _, r := range routes {
		out = append(out, SymfonyRouteRecord{
			Name:      r.Name,
			Path:      r.Path,
			URI:       r.URI,
			DeclRange: r.DeclRange,
		})
	}
	return out
}

func (s *Service) findSymfonyRoute(name string) *SymfonyRouteRecord {
	ws := s.runtime().Workspace
	for _, r := range ws.SymfonyRoutes {
		if r.Name == name {
			rec := SymfonyRouteRecord{
				Name:      r.Name,
				Path:      r.Path,
				URI:       r.URI,
				DeclRange: r.DeclRange,
			}
			return &rec
		}
	}
	return nil
}
