package mcpserver

import (
	"context"
	"encoding/json"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/Tusk-PHP/lsp/internal/analyzer"
	"github.com/Tusk-PHP/lsp/internal/completion"
	"github.com/Tusk-PHP/lsp/internal/config"
	"github.com/Tusk-PHP/lsp/internal/coverage"
	"github.com/Tusk-PHP/lsp/internal/hover"
	"github.com/Tusk-PHP/lsp/internal/inlayhint"
	"github.com/Tusk-PHP/lsp/internal/session"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/workspace"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const ServerName = "tusk-php"

// ServerVersion is overridden at startup from the binary's stamped version.
var ServerVersion = "0.5.0"

// ContractVersion is the stable wire-format version for MCP tool contracts.
// Increment when tool schemas or output shapes change incompatibly.
const ContractVersion = 1

const reindexTool = "tusk_reindex"

// Options configures New.
type Options struct {
	// RootPath is the workspace root; empty is the working directory.
	RootPath string
	// VendorCacheDir is where the index of the Composer dependencies is kept
	// between runs (indexing.UserCacheDir for the command); empty keeps none.
	VendorCacheDir string
	// Logger receives the server's log; nil discards it.
	Logger *slog.Logger
}

type Service struct {
	RootPath       string
	Framework      string
	logger         *slog.Logger
	vendorCacheDir string
	profileSource  atomic.Pointer[string]
	disk           diskState

	// Workspace is kept for tests and compatibility, but serving reads go
	// through runtime() so reindex can atomically swap the full immutable state.
	Workspace  *workspace.Bootstrapped
	Analyzer   *analyzer.Analyzer
	Completion *completion.Provider
	Hover      *hover.Provider
	InlayHint  *inlayhint.Provider
	// Session is the project's analysis; diagnostics come through it.
	Session      *session.Session
	Server       *mcp.Server
	runtimeState atomic.Pointer[serviceRuntime]
	coverage     *coverage.Store

	projectSummaryURI string
	dbSchemaURI       string
	phpSymbolsURI     string
	laravelRoutesURI  string
	laravelModelsURI  string
	symfonyRoutesURI  string
}

type serviceRuntime struct {
	Workspace  *workspace.Bootstrapped
	Analyzer   *analyzer.Analyzer
	Completion *completion.Provider
	Hover      *hover.Provider
	InlayHint  *inlayhint.Provider
	Session    *session.Session
}

type ReindexOutput struct {
	RootPath       string   `json:"rootPath"`
	Framework      string   `json:"framework"`
	IndexedFiles   int      `json:"indexedFiles"`
	RouteCount     int      `json:"routeCount"`
	SchemaSource   string   `json:"schemaSource"`
	SchemaTables   []string `json:"schemaTables,omitempty"`
	PHPVersion     string   `json:"phpVersion"`
	PHPVersionFrom string   `json:"phpVersionSource"`
}

const rangeUnits = " Ranges are zero-based; a character counts UTF-8 bytes from the start of the line."

func New(ctx context.Context, opts Options) (*Service, error) {
	rootPath, logger := opts.RootPath, opts.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	if rootPath == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return nil, err
		}
		rootPath = cwd
	}
	rootPath, err := filepath.Abs(rootPath)
	if err != nil {
		return nil, err
	}

	cfg, framework, profile, source, err := loadProjectMetadata(rootPath, logger)
	if err != nil {
		return nil, err
	}
	ws, files, err := buildWorkspace(ctx, workspace.Options{
		RootPath:       rootPath,
		Framework:      framework,
		Config:         cfg,
		Logger:         newStdLogger(logger),
		BuiltinProfile: profile,
		VendorCacheDir: opts.VendorCacheDir,
	})
	if err != nil {
		return nil, err
	}

	svc := &Service{
		RootPath:          rootPath,
		Framework:         framework,
		logger:            logger,
		vendorCacheDir:    opts.VendorCacheDir,
		Workspace:         ws,
		projectSummaryURI: "tusk://project/summary",
		dbSchemaURI:       "tusk://db/schema/compact",
		phpSymbolsURI:     "tusk://php/symbols",
		laravelRoutesURI:  "tusk://laravel/routes",
		laravelModelsURI:  "tusk://laravel/models",
		symfonyRoutesURI:  "tusk://symfony/routes",
		coverage:          coverage.NewStore(rootPath, cfg.CoverageReportPath, newStdLogger(logger)),
	}
	svc.profileSource.Store(&source)
	svc.installRuntime(svc.buildRuntime(ws))
	svc.disk.files = files

	svc.Server = mcp.NewServer(&mcp.Implementation{Name: ServerName, Version: ServerVersion}, &mcp.ServerOptions{
		Logger: logger,
	})
	svc.Server.AddReceivingMiddleware(svc.syncBeforeReads)
	svc.registerTools()
	svc.registerResources()

	return svc, nil
}

func (s *Service) Run(ctx context.Context) error {
	return s.Server.Run(ctx, &mcp.StdioTransport{})
}

func (s *Service) Dump(ctx context.Context, outDir string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if outDir == "" {
		outDir = filepath.Join(s.RootPath, ".tusk", "ai-context")
	}
	if !filepath.IsAbs(outDir) {
		outDir = filepath.Join(s.RootPath, outDir)
	}
	if err := os.MkdirAll(outDir, 0755); err != nil {
		return err
	}

	files := map[string]any{
		"db-schema.compact.json": compactSchemaDocument(s.runtime().Workspace.Schema),
		"symbols.json":           s.symbolCatalog(),
	}
	if err := writeFile(filepath.Join(outDir, "project-summary.md"), []byte(s.projectSummaryMarkdown())); err != nil {
		return err
	}
	for name, value := range files {
		if err := writeJSONFile(filepath.Join(outDir, name), value); err != nil {
			return err
		}
	}
	if s.Framework == "laravel" {
		if err := writeJSONFile(filepath.Join(outDir, "laravel-routes.json"), s.laravelRoutes()); err != nil {
			return err
		}
		if err := writeJSONFile(filepath.Join(outDir, "models.json"), s.laravelModels()); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) buildRuntime(ws *workspace.Bootstrapped) *serviceRuntime {
	rt := &serviceRuntime{Workspace: ws}
	rt.Session = session.New(ws, session.Options{Read: readFile, Logger: newStdLogger(nil)})

	rt.Completion = rt.Session.Completion()
	rt.Hover = rt.Session.Hover()
	rt.InlayHint = rt.Session.InlayHints()
	rt.Analyzer = rt.Session.Analyzer()
	return rt
}

func (s *Service) installRuntime(rt *serviceRuntime) {
	s.Workspace = rt.Workspace
	s.Analyzer = rt.Analyzer
	s.Completion = rt.Completion
	s.Hover = rt.Hover
	s.InlayHint = rt.InlayHint
	s.Session = rt.Session
	s.runtimeState.Store(rt)
}

func (s *Service) runtime() *serviceRuntime {
	rt := s.runtimeState.Load()
	if rt == nil {
		panic("mcp runtime not initialized")
	}
	return rt
}

func (s *Service) Reindex(ctx context.Context) (ReindexOutput, error) {
	s.disk.mu.Lock()
	defer s.disk.mu.Unlock()
	return s.rebuildLocked(ctx)
}

func (s *Service) rebuildLocked(ctx context.Context) (ReindexOutput, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cfg, _, profile, source, err := loadProjectMetadata(s.RootPath, s.logger)
	if err != nil {
		return ReindexOutput{}, err
	}
	ws, files, err := buildWorkspace(ctx, workspace.Options{
		RootPath:       s.RootPath,
		Framework:      s.Framework,
		Config:         cfg,
		Logger:         newStdLogger(s.logger),
		BuiltinProfile: profile,
		VendorCacheDir: s.vendorCacheDir,
	})
	if err != nil {
		return ReindexOutput{}, err
	}
	s.profileSource.Store(&source)
	s.installRuntime(s.buildRuntime(ws))
	s.disk.files = files
	return ReindexOutput{
		RootPath:       s.RootPath,
		Framework:      s.Framework,
		IndexedFiles:   len(ws.Index.GetAllFileURIs()),
		RouteCount:     routeCount(ws.RouteIndex),
		SchemaSource:   schemaSource(ws.Schema),
		SchemaTables:   sortedStrings(compactSchemaTableNames(ws.Schema)),
		PHPVersion:     profile.PHPVersion,
		PHPVersionFrom: source,
	}, nil
}

func loadConfig(rootPath string, logger *slog.Logger) (*config.Config, error) {
	cfg, err := config.LoadFromFile(filepath.Join(rootPath, config.FileName))
	if err != nil {
		return nil, err
	}
	for _, problem := range cfg.Problems() {
		logger.Warn("skipped part of the configuration", "problem", problem)
	}
	return cfg, nil
}

func loadProjectMetadata(rootPath string, logger *slog.Logger) (*config.Config, string, symbols.BuiltinProfile, string, error) {
	project, err := workspace.LoadProject(rootPath, func(msg string) { logger.Info(msg) })
	if err != nil {
		return nil, "", symbols.BuiltinProfile{}, "", err
	}
	for _, problem := range project.Config.Problems() {
		logger.Warn("skipped part of the configuration", "problem", problem)
	}
	return project.Config, project.Framework, project.Profile, project.ProfileSource, nil
}

func normalizedRelativePath(rootPath, absPath string) string {
	rel, err := filepath.Rel(rootPath, absPath)
	if err != nil {
		return filepath.ToSlash(absPath)
	}
	return filepath.ToSlash(rel)
}

func (s *Service) isPathReadable(absPath string) bool {
	if absPath == "" {
		return false
	}
	cleanRoot := filepath.Clean(s.RootPath)
	cleanPath := filepath.Clean(absPath)
	relCheck, err := filepath.Rel(cleanRoot, cleanPath)
	if err != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return false
	}
	rel := normalizedRelativePath(cleanRoot, cleanPath)
	if rel == "." {
		return true
	}
	ws := s.runtime().Workspace
	cfg := ws.Config()
	for _, deny := range cfg.AIDenyPaths() {
		deny = filepath.ToSlash(filepath.Clean(deny))
		if rel == deny || strings.HasPrefix(rel, deny+"/") {
			return false
		}
		// vendor stands for the packages, wherever composer.json has them.
		if uri := symbols.PathToURI(cleanPath); deny == "vendor" && ws.Index.InVendorDir(uri+"/") {
			return false
		}
	}
	allowed := cfg.AIRoots()
	if len(allowed) == 0 {
		return true
	}
	for _, root := range allowed {
		root = filepath.ToSlash(filepath.Clean(root))
		if rel == root || strings.HasPrefix(rel, root+"/") {
			return true
		}
	}
	return false
}

func writeJSONFile(path string, value any) error {
	body, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	body = append(body, '\n')
	return writeFile(path, body)
}

func writeFile(path string, body []byte) error {
	return os.WriteFile(path, body, 0644)
}

func newStdLogger(logger *slog.Logger) *log.Logger {
	return log.New(&slogWriter{logger: logger}, "", 0)
}

type slogWriter struct {
	logger *slog.Logger
}

func (w *slogWriter) Write(p []byte) (int, error) {
	if w.logger != nil {
		w.logger.Info(strings.TrimSpace(string(p)))
	}
	return len(p), nil
}

// readFile reads a file by URI, or returns "" when it can't be read.
func readFile(uri string) string {
	data, err := symbols.ReadURIText(uri)
	if err != nil {
		return ""
	}
	return data
}
