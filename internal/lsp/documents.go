package lsp

import (
	"errors"

	"github.com/Tusk-PHP/lsp/internal/indexing"
	"github.com/Tusk-PHP/lsp/internal/textpos"

	"github.com/Tusk-PHP/lsp/internal/document"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func (s *Server) handleDidOpen(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.DidOpenTextDocumentParams](msg)
	if !ok {
		return
	}
	uri := params.TextDocument.URI
	text := params.TextDocument.Text
	doc := s.openDocument(uri, params.TextDocument.Version, text)
	if _, err := symbols.URIToPath(uri); err != nil {
		s.logger.Printf("Opened a document that is not a file, kept under the client's URI: %v", err)
	}
	if !s.isPHPDocument(uri) {
		// Non-PHP documents (composer.json, tsconfig.json, …) are only
		// stored so providers that read source — e.g. composer-hover —
		// can serve them. We never PHP-parse or diagnose them.
		return
	}
	s.docIndex.reopened(uri)
	s.indexDocumentMaybeAsync(uri, doc.Text)
	if !s.clientPullsDiagnostics && s.folderFor(uri).config().DiagnosticsEnabled {
		s.publishDiagnosticsInBackground(doc)
	}
}

func (s *Server) openDocument(uri string, version int, text string) document.Snapshot {
	unsaved := s.folderFor(uri).index().GetFileSource(uri) != textpos.CoreText(text)
	return s.docs.Open(uri, version, text, unsaved)
}

func (s *Server) handleDidChange(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.DidChangeTextDocumentParams](msg)
	if !ok {
		return
	}
	if len(params.ContentChanges) == 0 {
		return
	}
	uri := params.TextDocument.URI
	doc, err := s.docs.Change(uri, params.TextDocument.Version, s.encoding, documentChanges(params.ContentChanges))
	switch {
	case errors.Is(err, document.ErrDiverged):
		return
	case errors.Is(err, document.ErrNotOpen):
		s.logger.Printf("didChange: %v", err)
		return
	case err != nil:
		s.logger.Printf("didChange: %v", err)
		s.sendNotification("window/showMessage", map[string]interface{}{
			"type":    protocol.MessageTypeError,
			"message": "Tusk PHP lost track of a document's text and reads it from disk until you close and reopen it: " + err.Error(),
		})
		s.showDivergedFromDisk(uri)
		return
	}
	s.documentChanged(doc)
}

func (s *Server) showDivergedFromDisk(uri string) {
	content, err := symbols.ReadURI(uri)
	if err != nil {
		s.logger.Printf("didChange: reading %s from disk while its text is unknown: %v; keeping the last text that applied", uri, err)
		return
	}
	if doc, ok := s.docs.ShowDiverged(uri, string(content)); ok {
		s.documentChanged(doc)
	}
}

func (s *Server) documentChanged(doc document.Snapshot) {
	if !s.isPHPDocument(doc.URI) {
		return
	}
	s.holdBackIndex(doc.URI)
	if !s.edits.queued {
		s.indexHeldBack()
	}
	if s.folderFor(doc.URI).config().DiagnosticsEnabled {
		s.scheduleDiagnostics(doc.URI)
	}
}

// isPHPDocument reports whether the URI points at a PHP source file.
// Used to gate PHP-only paths (indexing, diagnostics) so non-PHP
// documents — composer.json, tsconfig.json, etc. — can be opened
// without polluting the symbol index or generating diagnostics.
func (s *Server) isPHPDocument(uri string) bool {
	return indexing.SourcesFor(s.folderFor(uri).workspace.Framework).Has(uri)
}

func (s *Server) handleDidClose(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.DidCloseTextDocumentParams](msg)
	if !ok {
		return
	}
	uri := params.TextDocument.URI
	unsaved := s.docs.Close(uri)
	s.clientURIs.forget(uri)
	s.blade.forget(uri)
	s.cancelDiagnostics(uri)
	s.publishes.forget(uri)
	s.semanticResults.forget(uri)
	s.folderFor(uri).analysis.Closed(uri)
	if !s.isPHPDocument(uri) {
		return
	}
	s.docIndex.afterClose(uri, func() {
		path, err := symbols.URIToPath(uri)
		for _, f := range s.foldersWith(uri) {
			if err != nil {
				s.refreshModelsInBackground(f, f.workspace.RemoveFile(uri))
			} else if unsaved || f.workspace.IsVendorFile(uri) {
				s.queueRefresh(f, []string{path}, false)
			}
		}
	})
}

func (s *Server) handleDidSave(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.DidSaveTextDocumentParams](msg)
	if !ok {
		return
	}
	uri := params.TextDocument.URI
	folders := s.foldersWith(uri)
	if text, ok := s.savedText(uri, params.Text); ok {
		if !s.docs.Save(uri, text) {
			s.logger.Printf("didSave: %s is not open, so its saved text is not kept as an open document", uri)
		}
		if s.isPHPDocument(uri) {
			s.indexDocumentMaybeAsync(uri, textpos.CoreText(text))
		}
	} else {
		s.docs.MarkSaved(uri)
	}
	if path, err := symbols.URIToPath(uri); err == nil {
		for _, f := range folders {
			s.goSafe("container.Update", func() {
				if err := f.workspace.Container.Update(path); err != nil {
					s.logger.Printf("container: %v", err)
				}
			})
			s.goSafe("workspace.NamesChanged", func() { f.workspace.NamesChanged([]string{path}) })
		}
	}
	if !s.isPHPDocument(uri) {
		return
	}
	for _, f := range folders {
		if affectsComponents(f.root, uri) {
			f.session.Components().Invalidate()
		}
	}
	if f := folders[0]; f.config().DiagnosticsEnabled {
		s.goSafe("diagnostics.RunTools", func() {
			// PHPStan and Pint run on .php files only: Pint would reformat a
			// template, and PHPStan doesn't analyse .phtml unless configured to.
			if filePath, err := symbols.URIToPath(uri); err == nil && !indexing.IsTemplate(uri) && !f.analysis.RunTools(uri, filePath) {
				return
			}
			s.runSaveRules(f, uri)
			if doc, open := s.docs.Get(uri); open {
				s.publishDiagnostics(doc)
			}
		})
	}
}

// runSaveRules runs the on-save rules on uri's text as it was last saved, not
// on what was typed since, so undoing back to it finds their findings. A
// document saved again meanwhile is checked again, as this run may have
// replaced the newer save's findings, and one closed meanwhile keeps none.
func (s *Server) runSaveRules(f *folder, uri string) {
	for {
		saved, ok := s.docs.Saved(uri)
		if !ok {
			return
		}
		f.analysis.Saved(uri, saved)
		latest, open := s.docs.Saved(uri)
		if !open {
			f.analysis.Closed(uri)
			return
		}
		if latest == saved {
			return
		}
	}
}

func (s *Server) savedText(uri string, sent *string) (string, bool) {
	if sent != nil {
		return *sent, true
	}
	if doc, open := s.docs.Get(uri); !open || !doc.Diverged() {
		return "", false
	}
	content, err := symbols.ReadURI(uri)
	if err != nil {
		s.logger.Printf("didSave: reading %s, whose text diverged from the editor's, from disk: %v", uri, err)
		return "", false
	}
	return string(content), true
}

// getDocumentReader returns a function that reads document content by URI,
// falling back to disk if the document isn't open in the editor.
func (s *Server) getDocumentReader() func(string) string {
	return func(uri string) string {
		if source, ok := s.docs.Text(uri); ok {
			return source
		}
		// Fall back to reading from disk
		content, err := symbols.ReadURIText(uri)
		if err != nil {
			return ""
		}
		return content
	}
}

// openDocumentReader reads open documents only, returning "" for the rest so
// the caller falls back to the source the index keeps.
func (s *Server) openDocumentReader() func(string) string {
	return s.getDocument
}

// openTexts are the texts of the documents open at one moment, by URI.
type openTexts map[string]string

func (s *Server) openTexts() openTexts {
	docs := s.docs.All()
	texts := make(openTexts, len(docs))
	for _, doc := range docs {
		texts[doc.URI] = doc.Text
	}
	return texts
}

// read is openDocumentReader for the documents as they were.
func (t openTexts) read(uri string) string {
	return t[uri]
}

// changedSince returns a file that edit changes and whose text is no longer
// the one the edit was worked out from, with the documents in then open. A
// file that was closed was read as it is on disk. An empty document has
// nothing to edit: read has no way to say that it's open, so the edit is for
// the text the index still had.
func (s *Server) changedSince(then openTexts, edit *protocol.WorkspaceEdit) (uri string, changed bool) {
	if edit == nil {
		return "", false
	}
	for uri := range edit.Changes {
		before, wasOpen := then[uri]
		now, isOpen := s.docs.Text(uri)
		if !wasOpen && !isOpen {
			continue
		}
		if !wasOpen {
			before = textOnDiskOf(uri)
		}
		if !isOpen {
			now = textOnDiskOf(uri)
		}
		if now != before || before == "" {
			return uri, true
		}
	}
	return "", false
}

func textOnDiskOf(uri string) string {
	text, _ := textOnDisk(uri)
	return text.core
}

func (s *Server) getDocument(uri string) string {
	source, _ := s.docs.Text(uri)
	return source
}

// republishOpenDocuments re-runs diagnostics for every open PHP document f
// answers for.
// Called after async workspace + composer indexing settles so any findings
// that depended on a populated index (or were soft-moded during warm-up)
// produce their authoritative result.
func (s *Server) republishOpenDocuments(f *folder) {
	for _, doc := range s.docs.All() {
		if s.folderFor(doc.URI) == f && s.isPHPDocument(doc.URI) {
			s.publishDiagnostics(doc)
		}
	}
}

func documentChanges(events []protocol.TextDocumentContentChangeEvent) []document.Change {
	changes := make([]document.Change, len(events))
	for i, e := range events {
		changes[i].Text = e.Text
		if r := e.Range; r != nil {
			changes[i].Range = &document.Range{
				Start: document.Position{Line: r.Start.Line, Character: r.Start.Character},
				End:   document.Position{Line: r.End.Line, Character: r.End.Character},
			}
		}
	}
	return changes
}
