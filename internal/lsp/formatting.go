package lsp

import (
	"context"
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

// change records whether formatting is registered and reports whether that
// changed. The callers, initialized and the workspace refresh after it, run
// one after the other, so the requests reach the client in order.
func (f *formattingRegistration) change(registered bool) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.registered == registered {
		return false
	}
	f.registered = registered
	return true
}

// syncFormatting registers textDocument/formatting with a client that takes
// it dynamically once Pint can run, and unregisters it once Pint can't, so
// installing Pint or turning pintEnabled on needs no restart. Other clients
// get the capability from initialize, as Pint was then.
func (s *Server) syncFormatting() {
	if !s.clientRegistersFormatting {
		return
	}
	can := s.session.CanFormat()
	if !s.formatting.change(can) {
		return
	}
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
	if !s.isPHPDocument(uri) || indexing.IsTemplate(uri) || !s.session.CanFormat() {
		s.sendResponse(msg.ID, []protocol.TextEdit{})
		return
	}
	source := s.getDocument(uri)
	s.answerInBackground(msg, bladeRequest{uri: uri, source: source}, func(ctx context.Context) any {
		edits, _ := s.positionsOf(uri, source).convertTextEdits(uri, s.session.Format(ctx, source))
		if edits == nil {
			return []protocol.TextEdit{}
		}
		return edits
	})
}
