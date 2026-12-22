package lsp

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"time"

	"github.com/Tusk-PHP/lsp/internal/document"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

// A client gets its diagnostics one way. One that pulls them
// (textDocument/diagnostic) and takes workspace/diagnostic/refresh is never
// pushed any, as editors keep pushed and pulled diagnostics apart and would
// show each twice. Every other client is pushed them: one that pulls but
// can't be told to pull again would miss what a save or another file changes.
// Where the server would push a document again, it asks a client that pulls to
// refresh.

// diagnosticsRefreshDelay is how long a refresh waits for others to join it,
// as each one makes the client pull every document it shows.
const diagnosticsRefreshDelay = 50 * time.Millisecond

// diagnosticOptions is what initialize advertises, nil to a client that is
// pushed its diagnostics. PHP files do depend on each other, but
// interFileDependencies would have the client pull every open document after
// each keystroke's edit, while the server knows which edits change what other
// files read, and asks for a refresh after those.
func (s *Server) diagnosticOptions() *protocol.DiagnosticOptions {
	if !s.clientPullsDiagnostics {
		return nil
	}
	return &protocol.DiagnosticOptions{InterFileDependencies: false, WorkspaceDiagnostics: false}
}

// handleDiagnostic answers textDocument/diagnostic off the message loop with
// what is pushed to other clients: before the folder is indexed, without the
// rules that need the whole index. The refresh after indexing brings those.
func (s *Server) handleDiagnostic(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.DocumentDiagnosticParams](msg)
	if !ok {
		return
	}
	s.answerCancellable(msg, func(ctx context.Context) (any, *rpcError) {
		found, id := s.pulledDiagnostics(ctx, params.TextDocument.URI)
		if id == params.PreviousResultID {
			return protocol.UnchangedDocumentDiagnosticReport{Kind: protocol.DocumentDiagnosticReportUnchanged, ResultID: id}, nil
		}
		return protocol.FullDocumentDiagnosticReport{Kind: protocol.DocumentDiagnosticReportFull, ResultID: id, Items: found}, nil
	})
}

// pulledDiagnostics are the diagnostics of the document at uri and their
// result id, once it has gone unedited for the diagnostics delay and one of
// the diagSlots is free. When the document changed or moved to another folder
// meanwhile they are worked out again: an error instead would make some
// clients clear what they show. A document that isn't open has none, and
// neither has a cancelled ctx.
func (s *Server) pulledDiagnostics(ctx context.Context, uri string) ([]protocol.Diagnostic, string) {
	for {
		s.diagDebounce.settle(ctx, uri)
		if ctx.Err() != nil {
			return nil, ""
		}
		select {
		case s.diagSlots <- struct{}{}:
		case <-ctx.Done():
			return nil, ""
		}
		found, id, current := s.pullPass(uri)
		if current {
			return found, id
		}
	}
}

// pullPass is one pass of pulledDiagnostics, which holds a slot for it. It
// reports whether its result is still current.
func (s *Server) pullPass(uri string) (found []protocol.Diagnostic, id string, current bool) {
	defer func() { <-s.diagSlots }()
	doc, open := s.docs.Get(uri)
	if !open {
		return []protocol.Diagnostic{}, "closed", true
	}
	f := s.folderFor(uri)
	found = s.diagnosticsOf(f, doc)
	return found, diagnosticsResultID(doc, found), s.docs.Current(doc) && s.folderFor(uri) == f
}

// diagnosticsResultID stands for the diagnostics found in one version of a
// document. They depend on other files, the settings and the index too, so
// they are worked out for every pull, and the id only tells whether the client
// has them already; nothing is kept between pulls. The version is part of it
// because an editor moves its marks as the text under them is edited, so the
// same diagnostics have to be sent again to put them back.
func diagnosticsResultID(doc document.Snapshot, found []protocol.Diagnostic) string {
	h := fnv.New128a()
	_ = json.NewEncoder(h).Encode(found) // strings and numbers, into memory: it can't fail
	return fmt.Sprintf("%d-%x", doc.Version, h.Sum(nil))
}

// refreshDiagnostics asks a client that pulls to pull its documents again,
// after what their diagnostics are worked out from changed. Changes close
// together, such as saving all files, ask once.
func (s *Server) refreshDiagnostics() {
	if !s.diagRefresh.CompareAndSwap(false, true) {
		return
	}
	time.AfterFunc(diagnosticsRefreshDelay, func() {
		s.diagRefresh.Store(false)
		s.sendServerRequest("workspace/diagnostic/refresh", nil)
	})
}
