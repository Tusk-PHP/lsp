package lsp

import (
	"fmt"
	"path/filepath"
	"slices"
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

// watcherRegistration is the registration the client watches files by.
type watcherRegistration struct {
	mu    sync.Mutex
	id    string // empty when there is none
	count int
}

// watchFiles asks the client to report changed files in every folder. It is
// asked again whenever the folders change, under a new ID, as a client such
// as Neovim watches the folders it had when it was asked.
func (s *Server) watchFiles() {
	if !s.clientWatchesFiles {
		return
	}
	var watchers []protocol.FileSystemWatcher
	for _, f := range s.allFolders() {
		if f.root == "" {
			continue
		}
		for _, glob := range f.workspace.WatchGlobs() {
			if watcher := (protocol.FileSystemWatcher{GlobPattern: glob}); !slices.Contains(watchers, watcher) {
				watchers = append(watchers, watcher)
			}
		}
	}
	w := &s.fileWatchers
	w.mu.Lock()
	defer w.mu.Unlock()
	old := w.id
	w.id = ""
	if len(watchers) > 0 {
		watchers = append(watchers, protocol.FileSystemWatcher{GlobPattern: "**/*", Kind: protocol.WatchCreate | protocol.WatchDelete})
		w.count++
		w.id = fmt.Sprintf("tusk-php/watched-files/%d", w.count)
		s.sendServerRequest("client/registerCapability", protocol.RegistrationParams{
			Registrations: []protocol.Registration{{
				ID:              w.id,
				Method:          "workspace/didChangeWatchedFiles",
				RegisterOptions: protocol.DidChangeWatchedFilesRegistrationOptions{Watchers: watchers},
			}},
		})
	}
	if old != "" {
		s.sendServerRequest("client/unregisterCapability", protocol.UnregistrationParams{
			Unregisterations: []protocol.Unregistration{{ID: old, Method: "workspace/didChangeWatchedFiles"}},
		})
	}
}

func (s *Server) handleDidChangeWatchedFiles(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.DidChangeWatchedFilesParams](msg)
	if !ok {
		return
	}
	folders := s.allFolders()
	for _, f := range folders {
		s.filesChanged(f, params.Changes, len(folders) == 1)
	}
}

// filesChanged queues the changed files that are in f, or indexed as one of
// its dependencies, to be read again; all of them when f is the only folder.
func (s *Server) filesChanged(f *folder, changes []protocol.FileEvent, all bool) {
	configPath := f.workspace.ConfigPath()
	installedPath := f.workspace.InstalledPackagesPath()
	paths := make([]string, 0, len(changes))
	configChanged, vendor, installed := false, false, false
	for _, change := range changes {
		path, err := symbols.URIToPath(change.URI)
		if err != nil || !all && !f.contains(path) && !f.workspace.IsVendorFile(change.URI) {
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
	if all || configChanged || len(paths) > 0 {
		s.queueRefreshOf(f, paths, configChanged, vendor, installed)
	}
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
	for _, f := range s.allFolders() {
		s.queueRefresh(f, nil, true)
	}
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

func (w *watchedFiles) stop() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.timer != nil {
		w.timer.Stop()
	}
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
	select {
	case <-f.indexed:
	case <-f.closed:
		return
	}
	f.watch.refresh.Lock()
	defer f.watch.refresh.Unlock()
	paths, configChanged := f.watch.take()
	if len(paths) == 0 && !configChanged {
		return
	}
	in := s.inFolder(f)
	cfg := f.config()
	if configChanged {
		cfg = s.loadConfig(f)
		s.applyConfig(f, cfg)
	}
	stopProgress := s.reportIndexing(f, "Re-indexing"+in, false)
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
		s.logInfo(fmt.Sprintf("PHP LSP: PHP %s%s (source: %s)", result.Profile.PHPVersion, in, result.ProfileSource))
	}
	if result.Vendor {
		s.logInfo(fmt.Sprintf("PHP LSP: Re-indexed %d vendor files%s after a Composer change", result.VendorFiles, in))
	}
	if result.ProfileChange == workspace.GrammarsChanged {
		s.goSafe("workspace.ReparseForGrammars", func() { s.reparseForGrammars(f) })
	}
	s.handBackToEditor(result.EditorOpened)
	// The packages Composer installed may register components too.
	if result.Vendor || slices.ContainsFunc(result.Files, func(uri string) bool { return affectsComponents(f.root, uri) }) {
		f.session.Components().Invalidate()
	}
	if result.Composer {
		// Composer may have installed or removed PHPStan or Pint.
		f.session.FindTools()
	}
	if configChanged || result.Composer {
		s.syncFormatting()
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
