package lsp

import (
	"sync"
	"time"
)

// An edit to one file can change the diagnostics of another: a signature,
// a parent class, a visibility or a model's relation that the other file
// uses. Diagnostics of a document are worked out only when it changes, so
// after an edit changes what a file declares, the other open documents are
// checked again. Finding which of them read the edited file isn't reliable
// (a parent's parent, a trait, a model's attributes), and checking one again
// costs a few milliseconds, so all of them are.

// dependentsRecheck holds the pending re-check of the open documents.
type dependentsRecheck struct {
	mu     sync.Mutex
	timer  *time.Timer
	edited string // the document whose edit scheduled the pending re-check
}

func (r *dependentsRecheck) stop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.timer != nil {
		r.timer.Stop()
	}
}

// indexEditorText indexes the editor's text of uri, and schedules a re-check
// of the other open documents when the edit changed what uri declares.
// castDependents are as for workspace.IndexFile.
func (s *Server) indexEditorText(f *folder, uri, source string) (castDependents []string) {
	before := f.workspace.Index.FileSurface(uri)
	castDependents = f.workspace.IndexFile(uri, source)
	if f.workspace.Index.FileSurface(uri) != before {
		s.scheduleDependentsRecheck(f, uri)
	}
	return castDependents
}

// scheduleDependentsRecheck re-checks the open documents other than edited
// once no edit has changed a file's declarations for the diagnostics delay,
// so typing a signature checks them again once, when it pauses. Until the
// workspace is indexed there is nothing to do: every open document is
// checked again once it is.
func (s *Server) scheduleDependentsRecheck(f *folder, edited string) {
	select {
	case <-f.indexed:
	default:
		return
	}
	if !f.config().DiagnosticsEnabled {
		return
	}
	r := &f.dependents
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.timer != nil {
		r.timer.Stop()
	}
	r.edited = edited
	var t *time.Timer
	t = time.AfterFunc(s.diagDebounce.wait(), func() {
		r.mu.Lock()
		if r.timer != t {
			// Rescheduled after this timer fired.
			r.mu.Unlock()
			return
		}
		edited := r.edited
		r.timer, r.edited = nil, ""
		r.mu.Unlock()
		s.goSafe("recheckOpenDocuments", func() { s.recheckOpenDocuments(f, edited) })
	})
	r.timer = t
}

// recheckOpenDocuments works out the on-save rules' findings of the saved
// documents again, then publishes diagnostics again for the open PHP
// documents f answers for other than edited, in the background. edited is left
// out as its own diagnostics run after its last edit, which came after the
// last change to any other file's declarations; a document edited earlier is
// checked again, as a later edit to another file may have changed what it
// reads.
func (s *Server) recheckOpenDocuments(f *folder, edited string) {
	f.session.RecheckSaved()
	for _, doc := range s.docs.All() {
		if doc.URI != edited && s.folderFor(doc.URI) == f && s.isPHPDocument(doc.URI) {
			s.publishDiagnosticsInBackground(doc)
		}
	}
}
