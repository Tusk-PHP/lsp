package lsp

import (
	"context"
	"encoding/json"
	"strconv"

	"github.com/Tusk-PHP/lsp/internal/indexing"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

// handleCodeLens lists a file's lenses from its declarations alone, so it
// costs the same in any workspace; codeLens/resolve counts each one.
func (s *Server) handleCodeLens(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.CodeLensParams](msg)
	if !ok {
		return
	}
	uri := params.TextDocument.URI
	lenses := []protocol.CodeLens{}
	f := s.folderFor(uri)
	if f.config().CodeLens.Enabled && s.isPHPDocument(uri) && !indexing.IsBlade(uri) {
		source := s.getDocument(uri)
		lenses = append(lenses, s.positionsOf(uri, source).codeLensesOut(uri, f.session.Analyzer().CodeLenses(uri, source))...)
	}
	s.sendResponse(msg.ID, lenses)
}

// handleCodeLensResolve searches the workspace as find references does, so it
// answers off the message loop, and $/cancelRequest stops it.
func (s *Server) handleCodeLensResolve(msg *jsonRPCMessage) {
	lens, ok := s.decodeParams[protocol.CodeLens](msg)
	if !ok {
		return
	}
	s.answerCancellable(msg, func(ctx context.Context) (any, *rpcError) {
		f := s.folderFor(lens.Data.URI)
		done, ok := s.lensTurn(ctx, f)
		if !ok {
			return lens, nil
		}
		defer done()
		refs := f.session.Analyzer().CodeLensLocations(ctx, lens.Data, s.openDocumentReader())
		p := s.positions()
		p.known = refs.Sources
		lens.Command = showReferencesCommand(lens, p.locationsOut(refs.Locations))
		return lens, nil
	})
}

// lensTurn waits until f is indexed, as a count from part of it
// would be wrong, and until no other lens is being resolved: an editor asks
// for every lens on screen at once, and each search already uses every CPU.
// It reports false, with nothing to call, once ctx is done or f left the
// workspace; otherwise done passes the turn on.
func (s *Server) lensTurn(ctx context.Context, f *folder) (done func(), ok bool) {
	select {
	case <-f.indexed:
	case <-f.closed:
		return nil, false
	case <-ctx.Done():
		return nil, false
	}
	select {
	case s.lensSlot <- struct{}{}:
		return func() { <-s.lensSlot }, true
	case <-ctx.Done():
		return nil, false
	}
}

// showReferencesCommand is what clicking lens does. With no locations there
// is nothing to show, and an empty command makes the lens plain text.
func showReferencesCommand(lens protocol.CodeLens, locs []protocol.Location) *protocol.Command {
	command := &protocol.Command{Title: lensTitle(len(locs), lens.Data.Implementations)}
	if len(locs) == 0 {
		return command
	}
	command.Command = protocol.ClientCommandShowReferences
	for _, arg := range []any{lens.Data.URI, lens.Range.Start, locs} {
		raw, err := json.Marshal(arg)
		if err != nil {
			panic("encoding a lens argument: " + err.Error())
		}
		command.Arguments = append(command.Arguments, raw)
	}
	return command
}

func lensTitle(n int, implementations bool) string {
	noun := " reference"
	if implementations {
		noun = " implementation"
	}
	if n != 1 {
		noun += "s"
	}
	return strconv.Itoa(n) + noun
}

// refreshCodeLenses asks a client that takes it to request its lenses again,
// after the index they are counted from, or the setting, changed.
func (s *Server) refreshCodeLenses() {
	if s.clientRefreshesLenses {
		s.sendServerRequest("workspace/codeLens/refresh", nil)
	}
}
