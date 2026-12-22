package lsp

import (
	"context"

	"github.com/Tusk-PHP/lsp/internal/analyzer"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

func (s *Server) handlePrepareTypeHierarchy(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.TextDocumentPositionParams](msg)
	if !ok {
		return
	}
	p := s.positions()
	req, ok := s.phpRequest(params.TextDocument.URI, p.posIn(params.TextDocument.URI, params.Position))
	if !ok {
		s.sendResponse(msg.ID, nil)
		return
	}
	s.sendResponse(msg.ID, p.typeHierarchyOut(req.folder.session.Analyzer().PrepareTypeHierarchy(req.uri, req.source, req.pos)))
}

func (s *Server) handleTypeHierarchyRelations(msg *jsonRPCMessage, related func(*analyzer.Analyzer, protocol.TypeHierarchyItem) []protocol.TypeHierarchyItem) {
	params, ok := s.decodeParams[protocol.TypeHierarchyItemParams](msg)
	if !ok {
		return
	}
	s.sendResponse(msg.ID, s.positions().typeHierarchyOut(related(s.folderFor(params.Item.URI).session.Analyzer(), params.Item)))
}

func (s *Server) handlePrepareCallHierarchy(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.TextDocumentPositionParams](msg)
	if !ok {
		return
	}
	p := s.positions()
	req, ok := s.phpRequest(params.TextDocument.URI, p.posIn(params.TextDocument.URI, params.Position))
	if !ok {
		s.sendResponse(msg.ID, nil)
		return
	}
	s.sendResponse(msg.ID, p.typeHierarchyOut(req.folder.session.Analyzer().PrepareCallHierarchy(req.uri, req.source, req.pos)))
}

// handleIncomingCalls searches the workspace as find references does, so it
// answers off the message loop, and $/cancelRequest stops the search.
func (s *Server) handleIncomingCalls(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.CallHierarchyItemParams](msg)
	if !ok {
		return
	}
	s.answerCancellable(msg, func(ctx context.Context) (any, *rpcError) {
		calls, sources := s.folderFor(params.Item.URI).session.Analyzer().IncomingCalls(ctx, params.Item, s.openDocumentReader())
		p := s.positions()
		p.known = sources
		out := make([]protocol.CallHierarchyIncomingCall, len(calls))
		for i, call := range calls {
			out[i] = protocol.CallHierarchyIncomingCall{From: p.callHierarchyItemOut(call.From), FromRanges: p.rangesOut(call.From.URI, call.FromRanges)}
		}
		return out, nil
	})
}

func (s *Server) handleOutgoingCalls(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.CallHierarchyItemParams](msg)
	if !ok {
		return
	}
	s.answerCancellable(msg, func(context.Context) (any, *rpcError) {
		calls := s.folderFor(params.Item.URI).session.Analyzer().OutgoingCalls(params.Item, s.openDocumentReader())
		p := s.positions()
		out := make([]protocol.CallHierarchyOutgoingCall, len(calls))
		for i, call := range calls {
			out[i] = protocol.CallHierarchyOutgoingCall{To: p.callHierarchyItemOut(call.To), FromRanges: p.rangesOut(params.Item.URI, call.FromRanges)}
		}
		return out, nil
	})
}
