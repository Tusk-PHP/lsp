package lsp

import (
	"github.com/Tusk-PHP/lsp/internal/indexing"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

// Requests on a view's `wire:` attributes and `$wire` are answered on the
// view's own text, before Blade's and PHP's. Each returns ok false when the
// position isn't Livewire's.

func (s *Server) livewireCompletion(uri string, pos protocol.Position) ([]protocol.CompletionItem, bool) {
	return s.folderFor(uri).session.Completion().GetLivewireCompletions(uri, s.getDocument(uri), pos)
}

func (s *Server) livewireHover(uri string, pos protocol.Position) (*protocol.Hover, bool) {
	if !indexing.IsBlade(uri) {
		return nil, false
	}
	return s.folderFor(uri).session.Hover().GetLivewireHover(uri, s.getDocument(uri), pos)
}

func (s *Server) livewireDefinition(uri string, pos protocol.Position) ([]protocol.Location, bool) {
	if !indexing.IsBlade(uri) {
		return nil, false
	}
	return s.folderFor(uri).session.Analyzer().FindLivewireDefinition(uri, s.getDocument(uri), pos)
}

func (s *Server) livewireSignatureHelp(uri string, pos protocol.Position) (*protocol.SignatureHelp, bool) {
	if !indexing.IsBlade(uri) {
		return nil, false
	}
	return s.folderFor(uri).session.Analyzer().GetLivewireSignatureHelp(uri, s.getDocument(uri), pos)
}
