package lsp

import (
	"encoding/json"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/indexing"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

// A YAML document is opened and kept current like any other, but it is never
// indexed or checked as PHP. Completion and definition go to the YAML
// providers, which answer for a framework's config files (Symfony's container
// configuration); every other request on it gets an empty result.
//
// Twig templates are wired the same way (see twig.go), and a further non-PHP
// language would be: a predicate in indexing, a case in documentRequest, and
// Get…Completions / Find…Definition on the providers that dispatch to the
// framework.

// documentRequest answers a request on a document the PHP handlers must not
// see, and reports whether it did.
func (s *Server) documentRequest(msg *jsonRPCMessage) bool {
	// A pull of diagnostics is answered with a report for any document, never
	// with null.
	if msg.ID == nil || !strings.HasPrefix(msg.Method, "textDocument/") || msg.Method == "textDocument/diagnostic" {
		return false
	}
	var params struct {
		TextDocument struct {
			URI string `json:"uri"`
		} `json:"textDocument"`
	}
	if err := json.Unmarshal(msg.Params, &params); err != nil {
		return false
	}
	switch uri := params.TextDocument.URI; {
	case indexing.IsYAML(uri):
		s.handleYAMLRequest(msg)
	case indexing.IsTwig(uri):
		s.handleTwigRequest(msg)
	default:
		return false
	}
	return true
}

func (s *Server) handleYAMLRequest(msg *jsonRPCMessage) {
	switch msg.Method {
	case "textDocument/completion":
		params, ok := s.decodeParams[protocol.TextDocumentPositionParams](msg)
		if !ok {
			return
		}
		uri := params.TextDocument.URI
		p := s.positions()
		items := s.folderFor(uri).session.Completion().GetYAMLCompletions(uri, s.getDocument(uri), p.posIn(uri, params.Position))
		if items == nil {
			items = []protocol.CompletionItem{}
		}
		s.sendResponse(msg.ID, p.completionsOut(uri, items))
	case "textDocument/definition":
		params, ok := s.decodeParams[protocol.TextDocumentPositionParams](msg)
		if !ok {
			return
		}
		uri := params.TextDocument.URI
		p := s.positions()
		s.sendResponse(msg.ID, p.locationOut(s.folderFor(uri).session.Analyzer().FindYAMLDefinition(uri, s.getDocument(uri), p.posIn(uri, params.Position))))
	default:
		s.sendResponse(msg.ID, nil)
	}
}
