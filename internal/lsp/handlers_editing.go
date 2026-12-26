package lsp

import (
	"context"
	"slices"

	"github.com/Tusk-PHP/lsp/internal/analyzer"
	"github.com/Tusk-PHP/lsp/internal/composer/cardhover"
	"github.com/Tusk-PHP/lsp/internal/indexing"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

type completionParams struct {
	protocol.TextDocumentPositionParams
	Context *struct {
		TriggerCharacter string `json:"triggerCharacter"`
	} `json:"context"`
}

func (s *Server) handleCompletion(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[completionParams](msg)
	if !ok {
		return
	}
	uri := params.TextDocument.URI
	p := s.positions()
	pos := p.posIn(uri, params.Position)
	if indexing.IsBlade(uri) {
		if items, ok := s.livewireCompletion(uri, pos); ok {
			s.sendResponse(msg.ID, p.completionsOut(uri, items))
			return
		}
		if items, ok := s.bladeCompletion(uri, pos); ok {
			s.sendResponse(msg.ID, p.completionsOut(uri, items))
			return
		}
	} else if params.Context != nil && params.Context.TriggerCharacter == "@" {
		// `@` starts a Blade directive; in PHP it has nothing to complete.
		s.sendResponse(msg.ID, []protocol.CompletionItem{})
		return
	}
	req, ok := s.phpRequest(uri, pos)
	if !ok {
		s.sendResponse(msg.ID, []protocol.CompletionItem{})
		return
	}
	items := req.completions(req.folder.session.Completion().GetCompletions(req.uri, req.source, req.pos))
	if req.doc != nil {
		items = withViewVarCompletions(items, req.vars, req.template, req.offset)
	}
	if len(s.allFolders()) > 1 {
		for _, item := range items {
			if item.Data != nil {
				item.Data.Folder = req.folder.id
			}
		}
	}
	s.sendResponse(msg.ID, p.completionsOut(uri, items))
}

// handleCompletionResolve fills in the documentation and detail of a member
// item that were left out of the completion list.
func (s *Server) handleCompletionResolve(msg *jsonRPCMessage) {
	item, ok := s.decodeParams[protocol.CompletionItem](msg)
	if !ok {
		return
	}
	f := s.mainFolder()
	if item.Data != nil && item.Data.Folder != 0 {
		all := s.allFolders()
		i := slices.IndexFunc(all, func(f *folder) bool { return f.id == item.Data.Folder })
		if i < 0 {
			// The folder it came from was closed meanwhile.
			s.sendResponse(msg.ID, item)
			return
		}
		f = all[i]
	}
	s.sendResponse(msg.ID, f.session.Completion().ResolveCompletionItem(item))
}

func (s *Server) handleHover(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.TextDocumentPositionParams](msg)
	if !ok {
		return
	}
	uri := params.TextDocument.URI
	p := s.positions()
	pos := p.posIn(uri, params.Position)
	if cardhover.IsComposerJSON(uri) {
		s.sendResponse(msg.ID, p.hoverOut(uri, s.folderFor(uri).composerHover.Hover(uri, s.getDocument(uri), pos)))
		return
	}
	if h, ok := s.livewireHover(uri, pos); ok {
		s.sendResponse(msg.ID, p.hoverOut(uri, h))
		return
	}
	if h, ok := s.bladeHover(uri, pos); ok {
		s.sendResponse(msg.ID, p.hoverOut(uri, h))
		return
	}
	req, ok := s.phpRequest(uri, pos)
	if !ok {
		s.sendResponse(msg.ID, nil)
		return
	}
	h := req.hover(req.folder.session.Hover().GetHover(req.uri, req.source, req.pos))
	if req.doc != nil {
		h = req.folder.viewVarHover(h, req.vars, req.template, req.offset)
	}
	s.sendResponse(msg.ID, p.hoverOut(uri, h))
}

func (s *Server) handleSignatureHelp(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.TextDocumentPositionParams](msg)
	if !ok {
		return
	}
	uri := params.TextDocument.URI
	pos := s.positions().posIn(uri, params.Position)
	if help, ok := s.livewireSignatureHelp(uri, pos); ok {
		s.sendResponse(msg.ID, help)
		return
	}
	req, ok := s.phpRequest(uri, pos)
	if !ok {
		s.sendResponse(msg.ID, nil)
		return
	}
	s.sendResponse(msg.ID, req.folder.session.Analyzer().GetSignatureHelp(req.uri, req.source, req.pos))
}

func (s *Server) handlePrepareRename(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.TextDocumentPositionParams](msg)
	if !ok {
		return
	}
	uri := params.TextDocument.URI
	p := s.positions()
	pos := p.posIn(uri, params.Position)
	if member, req, ok := s.livewireMember(uri, pos); ok {
		s.sendResponse(msg.ID, p.prepareRenameOut(uri, req.folder.session.Analyzer().PrepareMemberRename(member)))
		return
	}
	req, ok := s.phpRequest(uri, pos)
	if !ok {
		s.sendResponse(msg.ID, nil)
		return
	}
	result := req.folder.session.Analyzer().PrepareRename(req.uri, req.source, req.pos)
	if result != nil && req.doc != nil {
		rng, ok := req.toView(result.Range)
		if !ok {
			s.sendResponse(msg.ID, nil)
			return
		}
		result.Range = rng
	}
	s.sendResponse(msg.ID, p.prepareRenameOut(uri, result))
}

func (s *Server) handleRename(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.RenameParams](msg)
	if !ok {
		return
	}
	p := s.positions()
	uri := params.TextDocument.URI
	pos := p.posIn(uri, params.Position)
	member, req, inView := s.livewireMember(uri, pos)
	if !inView {
		if req, ok = s.phpRequest(uri, pos); !ok {
			s.sendResponse(msg.ID, nil)
			return
		}
	}
	s.answerRename(msg, req, p, func(ctx context.Context, read func(string) string) (*protocol.WorkspaceEdit, error) {
		if inView {
			return req.folder.session.Analyzer().RenameMember(ctx, member, params.NewName, read)
		}
		return req.folder.session.Analyzer().Rename(ctx, req.uri, req.source, req.pos, params.NewName, read)
	})
}

// answerRename answers a request to rename or move something with the edit
// rename returns. rename
// is given the open documents as they are now to read, and its edit is sent
// only if every file it edits still has the text it was worked out from:
// otherwise the client is told the content changed.
func (s *Server) answerRename(msg *jsonRPCMessage, req bladeRequest, p *positions, rename func(ctx context.Context, read func(string) string) (*protocol.WorkspaceEdit, error)) {
	opened := s.openTexts()
	p.known = opened
	s.answerInBackground(msg, req, func(ctx context.Context) any {
		edit, err := rename(ctx, opened.read)
		if err != nil {
			return &rpcError{Code: codeRequestFailed, Message: err.Error()}
		}
		out := p.workspaceEditOut(req.workspaceEdit(edit))
		if uri, changed := s.changedSince(opened, out); changed {
			return contentModified(msg, uri)
		}
		return out
	})
}

func (s *Server) handleCodeAction(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.CodeActionParams](msg)
	if !ok {
		return
	}
	uri := params.TextDocument.URI
	source := s.getDocument(uri)
	p := s.positionsOf(uri, source)
	params.Range = p.rangeIn(uri, params.Range)
	params.Context.Diagnostics = p.diagnosticsIn(uri, params.Context.Diagnostics)
	if indexing.IsBlade(uri) {
		s.sendResponse(msg.ID, p.codeActionsOut(uri, analyzer.BladeIgnoreDiagnosticActions(uri, source, params, s.folderFor(uri).session.BladeProviders().Custom())))
		return
	}
	s.sendResponse(msg.ID, p.codeActionsOut(uri, s.folderFor(uri).session.Analyzer().GetCodeActions(uri, source, params)))
}

func (s *Server) handleInlayHint(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.InlayHintParams](msg)
	if !ok {
		return
	}
	uri := params.TextDocument.URI
	p := s.positionsOf(uri, s.getDocument(uri))
	req := s.phpDocument(uri)
	hints := []protocol.InlayHint{}
	if within, ok := req.fromView(p.rangeIn(uri, params.Range)); ok {
		found := req.folder.session.InlayHints().GetInlayHintsIn(req.uri, req.source, within, &req.folder.config().InlayHints)
		hints = append(hints, p.inlayHintsOut(uri, req.inlayHints(found))...)
	}
	s.sendResponse(msg.ID, hints)
}
