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
// A further non-PHP language (Twig, …) is wired the same way: a predicate in
// indexing, a case in documentRequest, and Get…Completions / Find…Definition
// on the providers that dispatch to the framework.

// documentRequest answers a request on a document the PHP handlers must not
// see, and reports whether it did.
func (s *Server) documentRequest(msg *jsonRPCMessage) bool {
	if msg.ID == nil || !strings.HasPrefix(msg.Method, "textDocument/") {
		return false
	}
	var params struct {
		TextDocument struct {
			URI string `json:"uri"`
		} `json:"textDocument"`
	}
	if err := json.Unmarshal(msg.Params, &params); err != nil || !indexing.IsYAML(params.TextDocument.URI) {
		return false
	}
	s.handleYAMLRequest(msg)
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
		items := s.completion.GetYAMLCompletions(uri, s.getDocument(uri), p.posIn(uri, params.Position))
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
		s.sendResponse(msg.ID, p.locationOut(s.analyzer.FindYAMLDefinition(uri, s.getDocument(uri), p.posIn(uri, params.Position))))
	default:
		s.sendResponse(msg.ID, nil)
	}
}
