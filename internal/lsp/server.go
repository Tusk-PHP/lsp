package lsp

import (
	"bufio"
	"fmt"
	"io"
	"log"
	"os"
	"runtime"
	"runtime/debug"
	"sync"
	"sync/atomic"

	"github.com/Tusk-PHP/lsp/internal/analyzer"
	"github.com/Tusk-PHP/lsp/internal/completion"
	"github.com/Tusk-PHP/lsp/internal/composer/cardhover"
	"github.com/Tusk-PHP/lsp/internal/config"
	"github.com/Tusk-PHP/lsp/internal/container"
	"github.com/Tusk-PHP/lsp/internal/coverage"
	"github.com/Tusk-PHP/lsp/internal/document"
	frameworklaravel "github.com/Tusk-PHP/lsp/internal/framework/laravel"
	"github.com/Tusk-PHP/lsp/internal/hover"
	"github.com/Tusk-PHP/lsp/internal/inlayhint"
	"github.com/Tusk-PHP/lsp/internal/models"
	"github.com/Tusk-PHP/lsp/internal/session"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/workspace"
)

const ServerName = "tusk-php"

// ServerVersion is overridden at startup from the binary's stamped version.
var ServerVersion = "0.5.0"

// largeDocThreshold is the line-count above which document indexing on
// didOpen/didChange is offloaded to a background goroutine via goSafe so
// that the JSON-RPC message loop is not stalled by expensive parses.
// Documents at or below this threshold are indexed synchronously, which
// keeps ordinary files (and all test fixtures) deterministic.
const largeDocThreshold = 5000

type Server struct {
	cfg           atomic.Pointer[config.Config]
	workspace     *workspace.Bootstrapped
	index         *symbols.Index
	container     *container.ContainerAnalyzer
	completion    *completion.Provider
	hover         *hover.Provider
	coverage      *coverage.Store
	composerHover *cardhover.Provider
	inlayHint     *inlayhint.Provider
	// session is the project's analysis: diagnostics and Blade; set by
	// initialize.
	session *session.Session
	// analysis is where diagnostics come from: the session, or a stand-in in
	// tests.
	analysis    fileAnalysis
	analyzer    *analyzer.Analyzer
	routeIndex  *frameworklaravel.RouteIndex
	schemaCache *models.SchemaCache
	docs        *document.Store
	// blade keeps the compiled PHP of open Blade views (see blade.go).
	blade bladeViews
	// writeMu keeps frames whole on the output stream (see writeMessage).
	writeMu sync.Mutex
	// publishes orders diagnostics publishes (see publishDiagnostics).
	publishes diagnosticsPublishes
	// requests are the requests answered off the message loop, which
	// $/cancelRequest can cancel (see answerCancellable).
	requests inflightRequests
	// docIndex orders background indexing of open documents.
	docIndex docIndexQueue
	// edits holds back indexing while a burst of edits is queued (see
	// documentChanged). Used by the message loop only.
	edits      editBurst
	clientURIs clientURIs
	// diagSlots bounds how many background diagnostics passes run at once
	// (see publishDiagnosticsInBackground).
	diagSlots chan struct{}
	// diagDebounce delays diagnostics after edits (see scheduleDiagnostics).
	diagDebounce diagDebouncer
	encoding     document.Encoding
	rootPath     string
	framework    string
	reader       *bufio.Reader
	writer       io.Writer
	logger       *log.Logger
	shutdown     bool
	strict       bool      // when true, recovered panics are re-raised after logging
	exitFunc     func(int) // called by the "exit" notification handler; defaults to os.Exit
	// dependents re-checks the other open documents after an edit changes
	// what a file declares (see scheduleDependentsRecheck).
	dependents dependentsRecheck
	// vendorCacheDir is where the workspace keeps the index of its Composer
	// dependencies between runs; see SetVendorCacheDir.
	vendorCacheDir string

	clientSupportsShowDocument bool
	clientWatchesFiles         bool
	clientAppliesEdits         bool // the client takes workspace/applyEdit
	clientRefreshesTokens      bool // the client takes workspace/semanticTokens/refresh
	// ownSkeletons are the URIs of the files createObject told the client to
	// create, until it reports them created: they get their text with it.
	ownSkeletons          sync.Map
	clientRefreshesLenses bool // the client takes workspace/codeLens/refresh
	// lensSlot is held while a code lens is resolved (see lensTurn).
	lensSlot chan struct{}
	// semanticResults keeps each open document's last semantic tokens, for delta requests.
	semanticResults       semanticResults
	initOptions           *config.ClientOptions
	clientSettings        atomic.Pointer[config.ClientOptions]
	fileConfig            atomic.Pointer[config.Config]
	configProblems        reportedProblems
	indexed               chan struct{}
	settled               chan struct{} // closed once the documents open at the end of indexing are published again
	modelsAnalyzed        chan struct{}
	watch                 watchedFiles
	coverageNotifications bool

	// clientSupportsWorkDoneProgress is whether the client takes
	// window/workDoneProgress/create, so indexing can report its progress.
	clientSupportsWorkDoneProgress bool

	// clientRegistersFormatting is whether the client takes formatting
	// through client/registerCapability, so it can follow Pint being
	// installed, removed, turned on or off; see syncFormatting.
	clientRegistersFormatting bool
	formatting                formattingRegistration

	// requestIDCounter generates unique IDs for server-to-client requests.
	// Accessed via atomic operations.
	requestIDCounter int64

	// manualFlagWarnedOnce ensures the "php_manual_open_on_definition is set but
	// client does not support window/showDocument" warning is emitted at most once
	// per session (logged during initialize).
	manualFlagWarnedOnce sync.Once

	// composerOpenFlagWarnedOnce mirrors manualFlagWarnedOnce for the
	// composer.openOnDefinition flag.
	composerOpenFlagWarnedOnce sync.Once
}

func NewServer(reader io.Reader, writer io.Writer, logger *log.Logger) *Server {
	s := &Server{index: symbols.NewIndex(), schemaCache: models.NewSchemaCache(), docs: document.NewStore(), indexed: make(chan struct{}), settled: make(chan struct{}), modelsAnalyzed: make(chan struct{}), diagSlots: make(chan struct{}, runtime.GOMAXPROCS(0)), lensSlot: make(chan struct{}, 1), reader: bufio.NewReaderSize(reader, readBufferSize), writer: writer, logger: logger, exitFunc: os.Exit}
	s.cfg.Store(config.DefaultConfig())
	return s
}

func (s *Server) config() *config.Config {
	return s.cfg.Load()
}

// SetVendorCacheDir sets where the index of the workspace's Composer
// dependencies is kept between runs, so that a restart reads back the files
// that haven't changed instead of parsing them. Empty, the default, keeps
// none. Call it before Run.
func (s *Server) SetVendorCacheDir(dir string) {
	s.vendorCacheDir = dir
}

// SetStrict enables or disables strict panic mode.
//
// In strict mode (strict=true) any panic recovered by recoverPanic — including
// panics that originate inside goSafe background goroutines — is re-raised
// after logging. This means a single recovered panic in any goroutine will
// terminate the process, making it suitable for conformance test harnesses that
// must treat "should-not-happen" panics as fatal failures rather than silently
// swallowing them.
//
// In the default (non-strict) mode all panics are caught, logged, and the
// server continues running; individual requests may silently return no result.
func (s *Server) SetStrict(strict bool) {
	s.strict = strict
}

// maxConsecutiveReadErrors is how many reads in a row can fail before Run stops.
const maxConsecutiveReadErrors = 100

func (s *Server) Run() error {
	s.logger.Println("PHP LSP server starting...")
	readErrors := 0
	for {
		msg, err := s.readMessage()
		if err != nil {
			if err == io.EOF {
				return nil
			}
			// A malformed message is worth skipping, but a stream that keeps failing
			// would otherwise spin here and log without end.
			readErrors++
			if readErrors >= maxConsecutiveReadErrors {
				return fmt.Errorf("giving up after %d read errors in a row: %w", readErrors, err)
			}
			s.logger.Printf("Read error: %v", err)
			continue
		}
		readErrors = 0
		func() {
			defer s.recoverPanic("handleMessage")
			s.edits.queued = s.messageQueued()
			s.handleMessage(msg)
			if !s.edits.queued {
				s.indexHeldBack()
			}
		}()
	}
}

// recoverPanic is intended to be called via defer. It catches any in-flight
// panic, logs it with a stack trace, and — when strict mode is active — re-
// raises it so the process terminates. This re-raise behaviour also applies to
// panics originating inside goSafe background goroutines; in strict mode even
// a background goroutine panic is fatal.
func (s *Server) recoverPanic(context string) {
	if r := recover(); r != nil {
		s.logger.Printf("Panic in %s: %v\n%s", context, r, debug.Stack())
		if s.strict {
			panic(r)
		}
	}
}

func (s *Server) goSafe(context string, fn func()) {
	go func() {
		defer s.recoverPanic(context)
		fn()
	}()
}
