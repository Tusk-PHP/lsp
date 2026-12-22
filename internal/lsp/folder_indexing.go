package lsp

import (
	"fmt"
	"slices"
	"sync"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/workspace"
)

// folderQueue holds the folders waiting to be indexed. They are indexed one
// after the other: together they would peak at the memory of all of them and
// make the first one ready later.
type folderQueue struct {
	mu      sync.Mutex
	waiting []*folder
	running bool
}

func (s *Server) indexFolders(folders []*folder) {
	q := &s.folderQueue
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, f := range folders {
		if f.queued {
			continue
		}
		f.queued = true
		// Until its files are indexed the classes it asks for are loaded one by one.
		f.index().SetClassLoader(f.workspace.ClassLoader())
		q.waiting = append(q.waiting, f)
	}
	if !q.running && len(q.waiting) > 0 {
		q.running = true
		s.goSafe("indexFolders", s.drainFolderQueue)
	}
}

func (s *Server) drainFolderQueue() {
	for f := s.nextFolder(); f != nil; f = s.nextFolder() {
		s.indexFolder(f)
	}
}

// nextFolder takes the next folder to index: the first with an open document,
// or else the first.
func (s *Server) nextFolder() *folder {
	q := &s.folderQueue
	q.mu.Lock()
	defer q.mu.Unlock()
	q.waiting = slices.DeleteFunc(q.waiting, (*folder).isClosed)
	if len(q.waiting) == 0 {
		q.running = false
		return nil
	}
	next := 0
	for _, doc := range s.docs.All() {
		if i := slices.Index(q.waiting, s.folderFor(doc.URI)); i >= 0 {
			next = i
			break
		}
	}
	f := q.waiting[next]
	q.waiting = slices.Delete(q.waiting, next, next+1)
	return f
}

// indexFolder indexes f and returns once it is ready to answer from; what
// reads the finished index, such as the models, goes on in the background.
func (s *Server) indexFolder(f *folder) {
	in := s.inFolder(f)
	var indexWg sync.WaitGroup
	indexWg.Add(2)
	stopProgress := s.reportIndexing(f, "Indexing"+in, true)
	s.goSafe("indexWorkspace", func() {
		defer indexWg.Done()
		indexed := f.workspace.IndexWorkspace()
		f.workspace.AnalyzeModelClasses()
		s.sendNotification("window/logMessage", map[string]interface{}{"type": protocol.MessageTypeInfo, "message": fmt.Sprintf("PHP LSP: Indexed %d files%s (%s framework)", indexed.Count, in, f.workspace.Framework)})
		if indexed.Truncated {
			s.sendNotification("window/logMessage", map[string]interface{}{"type": protocol.MessageTypeWarning, "message": "PHP LSP" + in + ": " + workspace.MaxIndexFilesWarning(f.config().MaxIndexFiles)})
		}
	})
	s.goSafe("indexComposerDeps", func() {
		defer indexWg.Done()
		vendorCount := f.workspace.IndexComposerDependencies()
		if vendorCount > 0 {
			s.sendNotification("window/logMessage", map[string]interface{}{"type": protocol.MessageTypeInfo, "message": fmt.Sprintf("PHP LSP: Indexed %d vendor files%s", vendorCount, in)})
		}
	})
	var settled sync.WaitGroup
	settled.Add(1)
	s.goSafe("postIndexSettle", func() {
		defer settled.Done()
		indexWg.Wait()
		stopProgress()
		// A template list read while vendor was being indexed lacks the
		// bundles whose classes weren't indexed yet.
		f.workspace.SymfonyTemplates.Invalidate()
		// Shopware's entity repositories are typed from the index, so they
		// are read before it is reported ready (tens of milliseconds).
		f.workspace.ScanShopwareEntities()
		s.indexUnsavedDocuments(f)
		f.index().MarkReady()
		close(f.indexed)
		s.logInfo("PHP LSP: Index ready" + in)
		s.republishOpenDocuments(f)
		s.refreshTokens()
		close(f.settled)
		releaseMemory()
	})
	s.goSafe("container.Analyze", func() {
		if err := f.workspace.Container.Analyze(); err != nil {
			s.logger.Printf("container: %v", err)
		}
	})
	s.goSafe("coverage.Refresh", f.coverage.Refresh)
	if s.coverageNotifications {
		s.goSafe("coverage.Watch", f.coverage.Watch)
	}
	if f.workspace.RouteIndex != nil {
		// Apart, so that a panic in one leaves the other.
		s.goSafe("laravelRoutes.ScanWorkspace", func() { _ = f.workspace.ScanRoutes() })
		s.goSafe("laravelAuthorization.ScanWorkspace", f.workspace.ScanAuthorization)
	}
	// Run model analysis after both workspace and vendor indexing complete
	s.goSafe("analyzeModels", func() {
		indexWg.Wait()
		f.workspace.AnalyzeModels()
		close(f.modelsAnalyzed)
	})
	s.goSafe("symfonyCommands", func() {
		indexWg.Wait()
		f.workspace.ScanSymfonyCommands()
		f.workspace.ScanSymfonyMessageHandlers()
		f.workspace.ScanSymfonyBundles()
		f.workspace.ScanDrupalHooks()
		f.workspace.ScanDrupalPlugins()
		f.workspace.ScanDrupalRoutes()
		// Message handlers and hook implementations count in lenses.
		s.refreshCodeLenses()
	})
	settled.Wait()
}

// indexUnsavedDocuments indexes the editor's text of the open documents that
// f read from disk while it was indexed.
func (s *Server) indexUnsavedDocuments(f *folder) {
	for _, doc := range s.docs.All() {
		if f.index().HasFile(doc.URI) && f.index().GetFileSource(doc.URI) != doc.Text {
			s.reindexOpenDocumentNow(doc.URI)
		}
	}
}
