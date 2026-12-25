package lsp

import (
	"context"

	"github.com/Tusk-PHP/lsp/internal/analyzer"
	"github.com/Tusk-PHP/lsp/internal/composer/cardhover"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

func (s *Server) handleDefinition(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.TextDocumentPositionParams](msg)
	if !ok {
		return
	}
	uri := params.TextDocument.URI
	p := s.positions()
	pos := p.posIn(uri, params.Position)

	if cardhover.IsComposerJSON(uri) {
		result := s.folderFor(uri).composerHover.Definition(uri, s.getDocument(uri), pos)
		if result.ExternalURL != "" && s.clientSupportsShowDocument {
			s.sendServerRequest("window/showDocument", protocol.ShowDocumentParams{
				URI:       result.ExternalURL,
				External:  true,
				TakeFocus: true,
			})
		}
		s.sendResponse(msg.ID, nil)
		return
	}

	if locs, ok := s.livewireDefinition(uri, pos); ok {
		s.sendResponse(msg.ID, p.locationsOut(locs))
		return
	}
	if locs, ok := s.bladeDefinition(uri, pos); ok {
		s.sendResponse(msg.ID, p.locationsOut(locs))
		return
	}
	req, ok := s.phpRequest(uri, pos)
	if !ok {
		s.sendResponse(msg.ID, nil)
		return
	}
	if req.doc != nil {
		if locs, ok := viewVarDefinition(req.vars, req.template, req.offset); ok {
			s.sendResponse(msg.ID, p.locationsOut(locs))
			return
		}
	}
	cfg := req.folder.config()
	openManual := cfg.PHPManualOpenOnDefinition && s.clientSupportsShowDocument
	result := req.folder.session.Analyzer().FindDefinitionWithManual(req.uri, req.source, req.pos, openManual, cfg.PHPManualLocale)

	if result.ExternalManualURL != "" {
		s.sendServerRequest("window/showDocument", protocol.ShowDocumentParams{
			URI:       result.ExternalManualURL,
			External:  true,
			TakeFocus: true,
		})
		s.sendResponse(msg.ID, nil)
		return
	}

	s.sendResponse(msg.ID, p.locationOut(req.location(result.Location)))
}

func (s *Server) handleDeclaration(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.TextDocumentPositionParams](msg)
	if !ok {
		return
	}
	uri := params.TextDocument.URI
	p := s.positions()
	pos := p.posIn(uri, params.Position)
	if locs, ok := s.livewireDefinition(uri, pos); ok {
		s.sendResponse(msg.ID, p.locationsOut(locs))
		return
	}
	if locs, ok := s.bladeDefinition(uri, pos); ok {
		s.sendResponse(msg.ID, p.locationsOut(locs))
		return
	}
	req, ok := s.phpRequest(uri, pos)
	if !ok {
		s.sendResponse(msg.ID, nil)
		return
	}
	s.sendResponse(msg.ID, p.locationOut(req.location(req.folder.session.Analyzer().FindDeclaration(req.uri, req.source, req.pos))))
}

func (s *Server) handleTypeDefinition(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.TextDocumentPositionParams](msg)
	if !ok {
		return
	}
	p := s.positions()
	req, ok := s.phpRequest(params.TextDocument.URI, p.posIn(params.TextDocument.URI, params.Position))
	if !ok {
		s.sendResponse(msg.ID, []protocol.Location{})
		return
	}
	s.sendResponse(msg.ID, p.locationsOut(req.locations(req.folder.session.Analyzer().FindTypeDefinition(req.uri, req.source, req.pos))))
}

func (s *Server) handleImplementation(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.TextDocumentPositionParams](msg)
	if !ok {
		return
	}
	p := s.positions()
	req, ok := s.phpRequest(params.TextDocument.URI, p.posIn(params.TextDocument.URI, params.Position))
	if !ok {
		s.sendResponse(msg.ID, []protocol.Location{})
		return
	}
	s.sendResponse(msg.ID, p.locationsOut(req.locations(req.folder.session.Analyzer().FindImplementation(req.uri, req.source, req.pos))))
}

func (s *Server) handleReferences(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.ReferenceParams](msg)
	if !ok {
		return
	}
	uri := params.TextDocument.URI
	p := s.positions()
	pos := p.posIn(uri, params.Position)
	if locs, ok := s.livewireReferences(params, pos); ok {
		s.sendResponse(msg.ID, p.locationsOut(locs))
		return
	}
	member, req, inView := s.livewireMember(uri, pos)
	if !inView {
		if req, ok = s.phpRequest(uri, pos); !ok {
			s.sendResponse(msg.ID, []protocol.Location{})
			return
		}
	}
	s.answerInBackground(msg, req, func(ctx context.Context) any {
		var refs analyzer.References
		if inView {
			refs = req.folder.session.Analyzer().MemberReferences(ctx, member, s.openDocumentReader())
		} else {
			refs = req.folder.session.Analyzer().References(ctx, req.uri, req.source, req.pos, s.openDocumentReader())
		}
		p.known = refs.Sources
		locs := refs.Locations
		if params.Context != nil && !params.Context.IncludeDeclaration {
			locs = refs.Uses()
		}
		return p.locationsOut(req.fromSource(locs))
	})
}

// answerInBackground answers a request whose cost grows with the workspace
// off the message loop, reporting its progress on the workDoneToken the
// client sent with it. An answer that is an *rpcError refuses the request. The
// answer is sent only if the document it was asked
// on is still the same text, open or, once closed, on disk; otherwise its
// positions may be stale, and the client is told the content changed.
// $/cancelRequest cancels answer's context (see answerCancellable).
func (s *Server) answerInBackground(msg *jsonRPCMessage, req bladeRequest, answer func(ctx context.Context) any) {
	s.answerCancellable(msg, func(ctx context.Context) (any, *rpcError) {
		result := func() any {
			progress := s.beginRequestProgress(msg)
			defer progress.end("")
			return answer(ctx)
		}()
		if s.getDocumentReader()(req.uri) != req.text() {
			return nil, contentModified(msg, req.uri)
		}
		if refusal, refused := result.(*rpcError); refused {
			return nil, refusal
		}
		return result, nil
	})
}

// contentModified refuses msg because the document at uri changed under it.
func contentModified(msg *jsonRPCMessage, uri string) *rpcError {
	return &rpcError{Code: codeContentModified, Message: msg.Method + ": " + uri + " changed while the request ran"}
}

type documentSymbolParams struct {
	TextDocument protocol.TextDocumentIdentifier `json:"textDocument"`
}

func (s *Server) handleDocumentSymbol(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[documentSymbolParams](msg)
	if !ok {
		return
	}
	uri := params.TextDocument.URI
	source := s.getDocument(uri)
	s.sendResponse(msg.ID, s.positionsOf(uri, source).documentSymbolsOut(uri, s.folderFor(uri).session.Analyzer().GetDocumentSymbols(uri, source)))
}

func (s *Server) handleFoldingRange(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.FoldingRangeParams](msg)
	if !ok {
		return
	}
	source := s.getDocument(params.TextDocument.URI)
	s.sendResponse(msg.ID, s.folderFor(params.TextDocument.URI).session.Analyzer().GetFoldingRanges(params.TextDocument.URI, source))
}

func (s *Server) handleDocumentHighlight(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.TextDocumentPositionParams](msg)
	if !ok {
		return
	}
	uri := params.TextDocument.URI
	p := s.positions()
	pos := p.posIn(uri, params.Position)
	if member, req, ok := s.livewireMember(uri, pos); ok {
		s.sendResponse(msg.ID, p.highlightsOut(uri, req.folder.session.Analyzer().MemberHighlights(member, req.template, pos)))
		return
	}
	req, ok := s.phpRequest(uri, pos)
	if !ok {
		s.sendResponse(msg.ID, []protocol.DocumentHighlight{})
		return
	}
	s.sendResponse(msg.ID, p.highlightsOut(uri, req.highlights(req.folder.session.Analyzer().DocumentHighlights(req.uri, req.source, req.pos, s.openDocumentReader()))))
}

func (s *Server) handleWorkspaceSymbol(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.WorkspaceSymbolParams](msg)
	if !ok {
		return
	}
	progress := s.beginRequestProgress(msg)
	var projects []*analyzer.Analyzer
	for _, f := range s.allFolders() {
		projects = append(projects, f.session.Analyzer())
	}
	symbols := s.positions().symbolInformationOut(analyzer.WorkspaceSymbols(params.Query, projects...))
	progress.end("")
	s.sendResponse(msg.ID, symbols)
}

func (s *Server) handleLinkedEditingRange(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.TextDocumentPositionParams](msg)
	if !ok {
		return
	}
	uri := params.TextDocument.URI
	p := s.positions()
	req, ok := s.phpRequest(uri, p.posIn(uri, params.Position))
	if !ok {
		s.sendResponse(msg.ID, nil)
		return
	}
	s.sendResponse(msg.ID, p.linkedEditingOut(uri, req.linkedEditing(req.folder.session.Analyzer().LinkedEditingRanges(req.uri, req.source, req.pos))))
}
