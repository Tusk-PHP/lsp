package lsp

import (
	"os"

	"github.com/Tusk-PHP/lsp/internal/indexing"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

func (s *Server) handleDocumentLink(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.DocumentLinkParams](msg)
	if !ok {
		return
	}
	uri := params.TextDocument.URI
	if indexing.IsBlade(uri) {
		s.sendResponse(msg.ID, []protocol.DocumentLink{})
		return
	}
	f := s.folderFor(uri)
	source := s.getDocument(uri)
	s.sendResponse(msg.ID, s.positionsOf(uri, source).documentLinksOut(uri, f.session.Analyzer().DocumentLinks(uri, source, f.root, fileExists)))
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
