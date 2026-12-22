package lsp

import (
	"sync/atomic"

	"github.com/Tusk-PHP/lsp/internal/composer/cardhover"
	"github.com/Tusk-PHP/lsp/internal/config"
	"github.com/Tusk-PHP/lsp/internal/coverage"
	"github.com/Tusk-PHP/lsp/internal/session"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/workspace"
)

// folder is a project the server answers for: its index, analysis, settings
// and the work queued on them. What belongs to the client's connection
// instead (open documents, output, requests, capabilities) is on Server.
type folder struct {
	root      string
	workspace *workspace.Bootstrapped
	session   *session.Session
	// analysis is where diagnostics come from: the session, or a stand-in in
	// tests.
	analysis      fileAnalysis
	coverage      *coverage.Store
	composerHover *cardhover.Provider

	cfg            atomic.Pointer[config.Config]
	fileConfig     atomic.Pointer[config.Config]
	configProblems reportedProblems

	watch watchedFiles
	// dependents re-checks the other open documents after an edit changes
	// what a file declares (see scheduleDependentsRecheck).
	dependents dependentsRecheck

	indexed        chan struct{}
	settled        chan struct{} // closed once the documents open at the end of indexing are published again
	modelsAnalyzed chan struct{}
}

func newFolder(root string) *folder {
	return &folder{root: root, indexed: make(chan struct{}), settled: make(chan struct{}), modelsAnalyzed: make(chan struct{})}
}

func (f *folder) config() *config.Config {
	return f.cfg.Load()
}

func (f *folder) index() *symbols.Index {
	return f.workspace.Index
}

// openFolder prepares the project at root, which startFolder then indexes.
func (s *Server) openFolder(root string) *folder {
	f := newFolder(root)
	cfg := s.loadConfig(f)
	framework := cfg.Framework
	if framework == "auto" {
		framework = config.DetectFramework(root)
	}
	s.logger.Printf("Detected framework: %s", framework)
	f.workspace = workspace.New(workspace.Options{
		RootPath:       root,
		Framework:      framework,
		Config:         cfg,
		Logger:         s.logger,
		BuiltinProfile: s.resolveBuiltinProfile(root, cfg),
		VendorCacheDir: s.vendorCacheDir,
	})
	f.session = session.New(f.workspace, session.Options{Read: s.getDocumentReader(), Logger: s.logger})
	f.analysis = f.session
	f.session.Completion().SetLazyResolve(s.clientResolvesDocumentation, s.clientResolvesDetail)
	f.session.Analyzer().SetClientCommands(s.clientCommands)
	f.coverage = coverage.NewStore(root, cfg.CoverageReportPath, s.logger)
	f.session.Hover().SetCoverage(f.coverage)
	if s.coverageNotifications {
		f.coverage.OnChange(func() { s.sendNotification("tusk/coverageChanged", nil) })
	}
	f.composerHover = cardhover.NewProvider(root, func() string { return f.workspace.Profile().PHPVersion })
	s.applyConfig(f, cfg)
	return f
}

// mainFolder is the folder that answers what is about no file in particular.
// It is nil before initialize.
func (s *Server) mainFolder() *folder {
	return s.folder
}

// folderFor is the folder that answers for the file or directory at uri.
func (s *Server) folderFor(uri string) *folder {
	return s.mainFolder()
}
