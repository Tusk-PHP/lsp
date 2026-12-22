package lsp

import (
	"github.com/Tusk-PHP/lsp/internal/analyzer"
	"github.com/Tusk-PHP/lsp/internal/indexing"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

// Requests on a view's `wire:` attributes and `$wire` are answered on the
// view's own text, before Blade's and PHP's; those on events in PHP files too.
// Each returns ok false when the position isn't Livewire's.

func (s *Server) livewireCompletion(uri string, pos protocol.Position) ([]protocol.CompletionItem, bool) {
	return s.folderFor(uri).session.Completion().GetLivewireCompletions(uri, s.getDocument(uri), pos)
}

func (s *Server) livewireHover(uri string, pos protocol.Position) (*protocol.Hover, bool) {
	return s.folderFor(uri).session.Hover().GetLivewireHover(uri, s.getDocument(uri), pos)
}

func (s *Server) livewireDefinition(uri string, pos protocol.Position) ([]protocol.Location, bool) {
	return s.folderFor(uri).session.Analyzer().FindLivewireDefinition(uri, s.getDocument(uri), pos)
}

func (s *Server) livewireReferences(params protocol.ReferenceParams, pos protocol.Position) ([]protocol.Location, bool) {
	uri := params.TextDocument.URI
	declarations := params.Context == nil || params.Context.IncludeDeclaration
	return s.folderFor(uri).session.Analyzer().FindLivewireReferences(uri, s.getDocument(uri), pos, declarations)
}

// livewireMember returns the component's member a view names at pos, in its
// markup or its PHP, and the request on the view's own text.
func (s *Server) livewireMember(uri string, pos protocol.Position) (analyzer.ViewMember, bladeRequest, bool) {
	if !indexing.IsBlade(uri) {
		return analyzer.ViewMember{}, bladeRequest{}, false
	}
	f, view := s.folderFor(uri), s.getDocument(uri)
	member, ok := f.session.Analyzer().LivewireMemberAt(uri, view, pos)
	return member, bladeRequest{folder: f, uri: uri, source: view, pos: pos, template: view}, ok
}

func (s *Server) livewireSignatureHelp(uri string, pos protocol.Position) (*protocol.SignatureHelp, bool) {
	if !indexing.IsBlade(uri) {
		return nil, false
	}
	return s.folderFor(uri).session.Analyzer().GetLivewireSignatureHelp(uri, s.getDocument(uri), pos)
}
