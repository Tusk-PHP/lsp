package lsp

import "github.com/Tusk-PHP/lsp/internal/protocol"

// handleTwigRequest answers a request on a Twig template: completion, hover
// and definition of the variables Symfony passes it. Like YAML, a template
// is never indexed or checked as PHP, and every other request on it gets an
// empty result.
func (s *Server) handleTwigRequest(msg *jsonRPCMessage) {
	switch msg.Method {
	case "textDocument/completion", "textDocument/hover", "textDocument/definition":
	default:
		s.sendResponse(msg.ID, nil)
		return
	}
	params, ok := s.decodeParams[protocol.TextDocumentPositionParams](msg)
	if !ok {
		return
	}
	uri := params.TextDocument.URI
	p := s.positions()
	f := s.folderFor(uri)
	source, pos := s.getDocument(uri), p.posIn(uri, params.Position)
	switch msg.Method {
	case "textDocument/completion":
		items := f.session.Completion().GetTwigCompletions(uri, source, pos)
		if items == nil {
			items = []protocol.CompletionItem{}
		}
		s.sendResponse(msg.ID, p.completionsOut(uri, items))
	case "textDocument/hover":
		s.sendResponse(msg.ID, p.hoverOut(uri, f.session.Hover().GetTwigHover(uri, source, pos)))
	case "textDocument/definition":
		s.sendResponse(msg.ID, p.locationsOut(f.session.Analyzer().FindTwigDefinition(uri, source, pos)))
	}
}
