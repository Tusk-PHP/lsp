package lsp

import (
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/Tusk-PHP/lsp/internal/document"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/session"
)

// Background work on open documents has to keep up with edits: a result
// worked out from an older version of a document must never replace one
// from a newer version. This file holds the two places where that can
// happen, indexing large documents and publishing diagnostics.

// docIndexQueue indexes documents in the background, the latest version of
// each one last. While a document is being indexed in the background, its
// newer versions wait here (only the newest is kept) instead of being
// indexed straight away, where they could finish before the older one.
type docIndexQueue struct {
	mu      sync.Mutex
	pending map[string]string // URI → newest source waiting to be indexed
	running map[string]bool   // URI → a background indexer is working on it
	closed  map[string]func() // URI → closed meanwhile: what to do once its indexer is done
}

// editBurst holds back indexing an edited document while more messages are
// already waiting to be read. A burst of keystrokes the server fell behind on
// re-indexes each file once, for its last version, instead of once per
// keystroke, so the request queued behind the burst isn't held up by work
// whose result the next edit throws away. Indexing catches up before any
// other message is handled and whenever the input runs dry, so requests and
// background work never see an index older than the text they read.
type editBurst struct {
	queued bool                // the next message has already arrived
	held   map[string]struct{} // URIs whose indexing is held back
}

func (s *Server) holdBackIndex(uri string) {
	if s.edits.held == nil {
		s.edits.held = make(map[string]struct{})
	}
	s.edits.held[uri] = struct{}{}
}

// indexHeldBack indexes the current text of every document whose indexing
// was held back.
func (s *Server) indexHeldBack() {
	for uri := range s.edits.held {
		delete(s.edits.held, uri)
		if doc, open := s.docs.Get(uri); open {
			s.indexDocumentMaybeAsync(uri, doc.Text)
		}
	}
}

// indexDocumentMaybeAsync indexes source synchronously for small documents
// (line count <= largeDocThreshold) so that ordinary editor interactions
// remain deterministic. Large documents are indexed in the background so the
// message loop isn't stalled, and so is every version of a document while a
// background index of it is still running, so versions land in order.
func (s *Server) indexDocumentMaybeAsync(uri, source string) {
	q := &s.docIndex
	q.mu.Lock()
	if !q.running[uri] && strings.Count(source, "\n") <= largeDocThreshold {
		q.mu.Unlock()
		for _, f := range s.foldersIndexing(uri) {
			s.refreshModelsInBackground(f, s.indexEditorText(f, uri, source))
		}
		return
	}
	start := q.queueLocked(uri, source)
	q.mu.Unlock()
	if start {
		s.goSafe("indexFileByURI:"+uri, func() { s.drainDocIndex(uri) })
	}
}

// foldersIndexing are the folders whose project has uri as a source file.
func (s *Server) foldersIndexing(uri string) []*folder {
	return slices.DeleteFunc(s.foldersWith(uri), func(f *folder) bool { return !f.workspace.Sources.Has(uri) })
}

func (s *Server) reindexOpenDocument(uri string) {
	if s.queueOpenDocument(uri) {
		s.goSafe("indexFileByURI:"+uri, func() { s.drainDocIndex(uri) })
	}
}

// reindexOpenDocumentNow is reindexOpenDocument for a caller off the message
// loop that needs the document indexed. An indexing already running takes the
// text instead.
func (s *Server) reindexOpenDocumentNow(uri string) {
	if s.queueOpenDocument(uri) {
		s.drainDocIndex(uri)
	}
}

func (s *Server) queueOpenDocument(uri string) (start bool) {
	q := &s.docIndex
	q.mu.Lock()
	defer q.mu.Unlock()
	source, open := s.docs.Text(uri)
	return open && q.queueLocked(uri, source)
}

func (q *docIndexQueue) queueLocked(uri, source string) bool {
	if q.pending == nil {
		q.pending = make(map[string]string)
		q.running = make(map[string]bool)
	}
	q.pending[uri] = source
	start := !q.running[uri]
	q.running[uri] = true
	return start
}

// drainDocIndex indexes the newest pending version of uri until none is left.
func (s *Server) drainDocIndex(uri string) {
	q := &s.docIndex
	for {
		q.mu.Lock()
		source, ok := q.pending[uri]
		if !ok {
			closed := q.doneLocked(uri)
			q.mu.Unlock()
			if closed != nil {
				closed()
			}
			return
		}
		delete(q.pending, uri)
		q.mu.Unlock()
		s.indexDocumentVersion(uri, source)
	}
}

func (s *Server) indexDocumentVersion(uri, source string) {
	defer s.recoverPanic("indexFileByURI:" + uri)
	for _, f := range s.foldersIndexing(uri) {
		f.workspace.RefreshModels(s.indexEditorText(f, uri, source))
	}
}

// refreshModelsInBackground re-analyses the model files uris, whose cast
// types an edit to another file may have changed, off the message loop.
func (s *Server) refreshModelsInBackground(f *folder, uris []string) {
	if len(uris) == 0 {
		return
	}
	s.goSafe("refreshModels", func() { f.workspace.RefreshModels(uris) })
}

func (q *docIndexQueue) doneLocked(uri string) func() {
	delete(q.running, uri)
	closed := q.closed[uri]
	delete(q.closed, uri)
	return closed
}

func (q *docIndexQueue) afterClose(uri string, then func()) {
	q.mu.Lock()
	delete(q.pending, uri)
	if q.running[uri] {
		if q.closed == nil {
			q.closed = make(map[string]func())
		}
		q.closed[uri] = then
		q.mu.Unlock()
		return
	}
	q.mu.Unlock()
	then()
}

func (q *docIndexQueue) reopened(uri string) {
	q.mu.Lock()
	delete(q.closed, uri)
	q.mu.Unlock()
}

// docIndexIdle reports whether no background indexing of uri is running or
// waiting.
func (s *Server) docIndexIdle(uri string) bool {
	q := &s.docIndex
	q.mu.Lock()
	defer q.mu.Unlock()
	return !q.running[uri]
}

// diagnosticsPublishes orders diagnostics publishes by when their pass
// started. Passes of one version of a document can still differ, as the
// index they read fills in (the unknown-* rules wait for the index to be
// ready) or a save adds its findings, so a pass that started earlier must
// not replace what a later one already sent.
type diagnosticsPublishes struct {
	mu      sync.Mutex
	started atomic.Uint64
	sent    map[string]uint64 // URI → the pass whose diagnostics the client has
}

func (p *diagnosticsPublishes) start() uint64 {
	return p.started.Add(1)
}

// claimLocked records pass as the one sent for uri, unless a later pass was
// sent already.
func (p *diagnosticsPublishes) claimLocked(uri string, pass uint64) bool {
	if p.sent[uri] > pass {
		return false
	}
	if p.sent == nil {
		p.sent = make(map[string]uint64)
	}
	p.sent[uri] = pass
	return true
}

func (p *diagnosticsPublishes) forget(uri string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.sent, uri)
}

// publishDiagnostics analyzes a snapshot of a document and sends its
// diagnostics, unless the document has changed or closed since the snapshot
// was taken, or a pass that started later has published already. Analysis
// can run in the background (after indexing settles, after PHPStan and Pint
// on save), and the message loop publishes for every edit; publishes.mu makes
// the checks and the send one step, so neither an older version's
// diagnostics nor an older pass's arrive after a newer one's. A client that
// pulls is asked to pull again instead.
func (s *Server) publishDiagnostics(doc document.Snapshot) {
	if s.clientPullsDiagnostics {
		s.refreshDiagnostics()
		return
	}
	pass := s.publishes.start()
	diagnostics := s.diagnosticsOf(s.folderFor(doc.URI), doc)
	s.publishes.mu.Lock()
	defer s.publishes.mu.Unlock()
	if !s.docs.Current(doc) || !s.publishes.claimLocked(doc.URI, pass) {
		return
	}
	s.sendNotification("textDocument/publishDiagnostics", map[string]interface{}{"uri": doc.URI, "diagnostics": diagnostics})
}

// diagnosticsOf analyzes doc, which f answers for, and returns its
// diagnostics in the client's columns: none, never nil, for a document that
// isn't PHP or with diagnostics turned off.
func (s *Server) diagnosticsOf(f *folder, doc document.Snapshot) []protocol.Diagnostic {
	if !f.config().DiagnosticsEnabled || !s.isPHPDocument(doc.URI) {
		return []protocol.Diagnostic{}
	}
	found := session.LSPDiagnostics(f.analysis.Analyze(doc.URI, doc.Text))
	return s.positionsOf(doc.URI, doc.Text).diagnosticsOut(doc.URI, found)
}
