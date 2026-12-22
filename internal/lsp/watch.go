package lsp

import (
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"github.com/Tusk-PHP/lsp/internal/config"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/workspace"
)

const watchedFilesDelay = 200 * time.Millisecond

// vendorFilesDelay is how long changes to Composer's dependencies wait for
// the next change: Composer replaces a package's files over seconds and
// writes installed.json last, which indexes them all again at once. A vendor
// file changed by hand is indexed again after it.
const vendorFilesDelay = 2 * time.Second

type watchedFiles struct {
	mu        sync.Mutex
	paths     map[string]struct{}
	config    bool
	vendor    bool
	installed bool
	timer     *time.Timer
	refresh   sync.Mutex
}

func (s *Server) watchFiles(f *folder) {
	if !s.clientWatchesFiles || f.root == "" {
		return
	}
	globs := f.workspace.WatchGlobs()
	watchers := make([]protocol.FileSystemWatcher, len(globs), len(globs)+1)
	for i, glob := range globs {
		watchers[i] = protocol.FileSystemWatcher{GlobPattern: glob}
	}
	watchers = append(watchers, protocol.FileSystemWatcher{GlobPattern: "**/*", Kind: protocol.WatchCreate | protocol.WatchDelete})
	s.sendServerRequest("client/registerCapability", protocol.RegistrationParams{
		Registrations: []protocol.Registration{{
			ID:              "tusk-php/watched-files",
			Method:          "workspace/didChangeWatchedFiles",
			RegisterOptions: protocol.DidChangeWatchedFilesRegistrationOptions{Watchers: watchers},
		}},
	})
}

func (s *Server) handleDidChangeWatchedFiles(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.DidChangeWatchedFilesParams](msg)
	if !ok {
		return
	}
	f := s.mainFolder()
	configPath := f.workspace.ConfigPath()
	installedPath := f.workspace.InstalledPackagesPath()
	paths := make([]string, 0, len(params.Changes))
	configChanged, vendor, installed := false, false, false
	for _, change := range params.Changes {
		path, err := symbols.URIToPath(change.URI)
		if err != nil {
			continue
		}
		if filepath.Clean(path) == configPath {
			configChanged = true
			continue
		}
		installed = installed || filepath.Clean(path) == installedPath
		vendor = vendor || f.workspace.IsVendorFile(change.URI)
		paths = append(paths, path)
	}
	s.queueRefreshOf(f, paths, configChanged, vendor, installed)
}

func (s *Server) handleDidChangeConfiguration(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.DidChangeConfigurationParams](msg)
	if !ok {
		return
	}
	settings, err := tuskSettings(params.Settings)
	if err != nil {
		s.logger.Printf("workspace/didChangeConfiguration: %v", err)
		s.sendNotification("window/showMessage", map[string]interface{}{
			"type":    protocol.MessageTypeError,
			"message": "Tusk PHP ignored the new settings: " + err.Error(),
		})
		return
	}
	if settings == nil {
		return
	}
	s.clientSettings.Store(settings)
	s.queueRefresh(s.mainFolder(), nil, true)
}

func (s *Server) queueRefresh(f *folder, paths []string, configChanged bool) {
	s.queueRefreshOf(f, paths, configChanged, false, false)
}

// queueRefreshOf queues paths to index again, once no change came for the
// delay: vendorFilesDelay while vendor files changed and installed.json
// didn't, so a Composer run is indexed once, when it is done.
func (s *Server) queueRefreshOf(f *folder, paths []string, configChanged, vendor, installed bool) {
	w := &f.watch
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.paths == nil {
		w.paths = make(map[string]struct{})
	}
	for _, path := range paths {
		w.paths[path] = struct{}{}
	}
	w.config = w.config || configChanged
	w.vendor = w.vendor || vendor
	w.installed = w.installed || installed
	delay := watchedFilesDelay
	if w.vendor && !w.installed {
		delay = vendorFilesDelay
	}
	if w.timer != nil {
		w.timer.Stop()
	}
	w.timer = time.AfterFunc(delay, func() {
		s.goSafe("workspace.Refresh", func() { s.refreshWorkspace(f) })
	})
}

func (w *watchedFiles) take() ([]string, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	paths := make([]string, 0, len(w.paths))
	for path := range w.paths {
		paths = append(paths, path)
	}
	configChanged := w.config
	w.paths, w.config, w.vendor, w.installed = nil, false, false, false
	return paths, configChanged
}

func (s *Server) refreshWorkspace(f *folder) {
	<-f.indexed
	f.watch.refresh.Lock()
	defer f.watch.refresh.Unlock()
	paths, configChanged := f.watch.take()
	if len(paths) == 0 && !configChanged {
		return
	}
	cfg := f.config()
	if configChanged {
		cfg = s.loadConfig(f)
		s.applyConfig(f, cfg)
	}
	stopProgress := s.reportIndexing(f, "Re-indexing", false)
	result, err := f.workspace.Refresh(workspace.Refresh{
		Paths:      paths,
		Profile:    configChanged,
		Config:     func() (*config.Config, error) { return cfg, nil },
		EditorOwns: s.isOpenAt,
	})
	stopProgress()
	if err != nil {
		s.logger.Printf("workspace refresh: %v", err)
		s.sendNotification("window/logMessage", map[string]interface{}{
			"type":    protocol.MessageTypeWarning,
			"message": "PHP LSP: some changed files could not be re-indexed: " + err.Error(),
		})
	}
	if result.ProfileChange != workspace.ProfileKept {
		s.logInfo(fmt.Sprintf("PHP LSP: PHP %s (source: %s)", result.Profile.PHPVersion, result.ProfileSource))
	}
	if result.Vendor {
		s.logInfo(fmt.Sprintf("PHP LSP: Re-indexed %d vendor files after a Composer change", result.VendorFiles))
	}
	if result.ProfileChange == workspace.GrammarsChanged {
		s.goSafe("workspace.ReparseForGrammars", func() { s.reparseForGrammars(f) })
	}
	s.handBackToEditor(result.EditorOpened)
	for _, uri := range result.Files {
		if affectsComponents(f.root, uri) {
			f.session.Components().Invalidate()
			break
		}
	}
	if result.Composer {
		// Composer may have installed or removed PHPStan or Pint.
		f.session.FindTools()
	}
	if configChanged || result.Composer {
		s.syncFormatting(f)
	}
	if configChanged {
		f.session.ReanalyzeSaved()
	}
	if len(result.Files) > 0 || result.Composer || result.ProfileChange != workspace.ProfileKept || configChanged {
		s.republishOpenDocuments(f)
		s.refreshCodeLenses()
	}
}

func (s *Server) reparseForGrammars(f *folder) {
	if f.workspace.ReparseForGrammars() > 0 {
		s.republishOpenDocuments(f)
		s.refreshCodeLenses()
	}
}

func (s *Server) handBackToEditor(uris []string) {
	for _, uri := range uris {
		if _, open := s.docs.Get(uri); open {
			s.reindexOpenDocument(uri)
		}
	}
}

func (s *Server) isOpenAt(path string) bool {
	_, open := s.docs.Get(symbols.PathToURI(path))
	return open
}
