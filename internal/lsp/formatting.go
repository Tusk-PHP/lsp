package lsp

import (
	"context"
	"slices"
	"sync"

	"github.com/Tusk-PHP/lsp/internal/indexing"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

const formattingRegistrationID = "tusk-php/formatting"

// formattingRegistration is whether textDocument/formatting is registered
// with a client that registers it dynamically.
type formattingRegistration struct {
	mu         sync.Mutex
	registered bool
}

// canFormat reports whether Pint can run in any of the folders.
func (s *Server) canFormat() bool {
	return slices.ContainsFunc(s.allFolders(), func(f *folder) bool { return f.session.CanFormat() })
}

// syncFormatting registers textDocument/formatting with a client that takes
// it dynamically once Pint can run, and unregisters it once Pint can't, so
// installing Pint or turning pintEnabled on needs no restart. Other clients
// get the capability from initialize, as Pint was then. Several folders may
// call it at once: the lock keeps the requests in order.
func (s *Server) syncFormatting() {
	if !s.clientRegistersFormatting {
		return
	}
	s.formatting.mu.Lock()
	defer s.formatting.mu.Unlock()
	can := s.canFormat()
	if can == s.formatting.registered {
		return
	}
	s.formatting.registered = can
	if can {
		s.sendServerRequest("client/registerCapability", protocol.RegistrationParams{
			Registrations: []protocol.Registration{{
				ID:              formattingRegistrationID,
				Method:          "textDocument/formatting",
				RegisterOptions: protocol.TextDocumentRegistrationOptions{},
			}},
		})
		return
	}
	s.sendServerRequest("client/unregisterCapability", protocol.UnregistrationParams{
		Unregisterations: []protocol.Unregistration{{ID: formattingRegistrationID, Method: "textDocument/formatting"}},
	})
}

// handleFormatting answers Format Document with the edits Laravel Pint makes
// to the open text. Pint runs off the message loop, on a temporary copy;
// templates are left alone, as Pint would reformat their markup.
func (s *Server) handleFormatting(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.DocumentFormattingParams](msg)
	if !ok {
		return
	}
	uri := params.TextDocument.URI
	f := s.folderFor(uri)
	if !s.isPHPDocument(uri) || indexing.IsTemplate(uri) || !f.session.CanFormat() {
		s.sendResponse(msg.ID, []protocol.TextEdit{})
		return
	}
	source := s.getDocument(uri)
	s.answerInBackground(msg, bladeRequest{uri: uri, source: source}, func(ctx context.Context) any {
		edits, _ := s.positionsOf(uri, source).convertTextEdits(uri, f.session.Format(ctx, source))
		return edits
	})
}
