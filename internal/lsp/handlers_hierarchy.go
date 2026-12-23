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
	items, sources := req.folder.session.Analyzer().PrepareTypeHierarchy(req.uri, req.source, req.pos, s.openDocumentReader())
	out := s.positions()
	out.known = sources
	s.sendResponse(msg.ID, out.typeHierarchyOut(items))
}

// typeRelations is analyzer.Analyzer's Supertypes or Subtypes.
type typeRelations func(*analyzer.Analyzer, context.Context, protocol.TypeHierarchyItem, func(string) string) ([]protocol.TypeHierarchyItem, map[string]string)

// handleTypeHierarchyRelations reads the file of every class it returns, and a
// class can have any number below it, so it answers off the message loop.
func (s *Server) handleTypeHierarchyRelations(msg *jsonRPCMessage, related typeRelations) {
	params, ok := s.decodeParams[protocol.TypeHierarchyItemParams](msg)
	if !ok {
		return
	}
	s.answerCancellable(msg, func(ctx context.Context) (any, *rpcError) {
		item := params.Item
		if item.Data.FQN == "" {
			item.SelectionRange = s.positions().rangeIn(item.URI, item.SelectionRange)
		}
		items, sources := related(s.folderFor(item.URI).session.Analyzer(), ctx, item, s.openDocumentReader())
		p := s.positions()
		p.known = sources
		return p.typeHierarchyOut(items), nil
	})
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
