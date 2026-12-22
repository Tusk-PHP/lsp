package lsp

import (
	"fmt"
	"sync"
	"time"

	"github.com/Tusk-PHP/lsp/internal/config"
	"github.com/Tusk-PHP/lsp/internal/document"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/workspace"
)

func (s *Server) handleInitialize(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[initializeParams](msg)
	if !ok {
		return
	}
	root := params.RootPath
	if path, err := symbols.URIToPath(params.RootURI); err == nil {
		root = path
	}
	s.logger.Printf("Initializing for workspace: %s", root)
	s.initOptions = params.InitializationOptions.settings()
	s.encoding = document.Negotiate(params.Capabilities.General.PositionEncodings)
	s.clientSupportsShowDocument = params.Capabilities.Window.ShowDocument.Support
	s.clientWatchesFiles = params.Capabilities.Workspace.DidChangeWatchedFiles.DynamicRegistration
	s.clientAppliesEdits = params.Capabilities.Workspace.ApplyEdit
	s.clientRefreshesTokens = params.Capabilities.Workspace.SemanticTokens.RefreshSupport
	s.clientRefreshesLenses = params.Capabilities.Workspace.CodeLens.RefreshSupport
	s.clientSupportsWorkDoneProgress = params.Capabilities.Window.WorkDoneProgress
	s.clientRegistersFormatting = params.Capabilities.TextDocument.Formatting.DynamicRegistration
	if !s.clientSupportsShowDocument {
		s.logger.Printf("PHP LSP: client does not advertise window/showDocument support; builtin Cmd+Click → manual will be disabled if enabled in config")
	}
	// Clients that resolve documentation and detail later get member items
	// without them, which keeps long member lists cheap to send.
	for _, prop := range params.Capabilities.TextDocument.Completion.CompletionItem.ResolveSupport.Properties {
		switch prop {
		case "documentation":
			s.clientResolvesDocumentation = true
		case "detail":
			s.clientResolvesDetail = true
		}
	}
	if opts := params.InitializationOptions; opts != nil {
		s.coverageNotifications = opts.CoverageNotifications
		s.clientCommands = opts.ClientCommands
	}
	s.folder = s.openFolder(root)
	s.sendResponse(msg.ID, protocol.InitializeResult{
		Capabilities: protocol.ServerCapabilities{
			PositionEncoding: s.encoding.String(),
			TextDocumentSync: protocol.TextDocumentSyncOptions{
				OpenClose: true,
				Change:    protocol.TextDocumentSyncIncremental,
				Save:      &protocol.SaveOptions{IncludeText: false},
			},
			CompletionProvider:         &protocol.CompletionOptions{TriggerCharacters: []string{".", ">", ":", "$", "\\", "|", "#", "[", "(", "'", "\"", "@"}, ResolveProvider: true},
			HoverProvider:              true,
			DefinitionProvider:         true,
			TypeHierarchyProvider:      true,
			LinkedEditingRangeProvider: true,
			DocumentLinkProvider:       &protocol.DocumentLinkOptions{},
			DeclarationProvider:        true,
			TypeDefinitionProvider:     true,
			ImplementationProvider:     true,
			ReferencesProvider:         true,
			DocumentSymbolProvider:     true,
			DocumentHighlightProvider:  true,
			FoldingRangeProvider:       true,
			WorkspaceSymbolProvider:    true,
			SignatureHelpProvider:      &protocol.SignatureHelpOptions{TriggerCharacters: []string{"(", ","}},
			RenameProvider:             &protocol.RenameOptions{PrepareProvider: true},
			CodeActionProvider:         &protocol.CodeActionOptions{CodeActionKinds: protocol.CodeActionKinds},
			ExecuteCommandProvider:     &protocol.ExecuteCommandOptions{Commands: protocol.Commands},
			InlayHintProvider:          &protocol.InlayHintOptions{ResolveProvider: false},
			SelectionRangeProvider:     true,
			CallHierarchyProvider:      true,
			CodeLensProvider:           &protocol.CodeLensOptions{ResolveProvider: true},
			SemanticTokensProvider: &protocol.SemanticTokensOptions{
				Legend: SemanticTokensLegend,
				Full:   protocol.SemanticTokensFullOptions{Delta: true},
				Range:  true,
			},
			DocumentFormattingProvider: !s.clientRegistersFormatting && s.mainFolder().session.CanFormat(),
			Workspace:                  &protocol.WorkspaceCapabilities{FileOperations: s.fileOperations()},
			Experimental:               &protocol.ExperimentalCapabilities{TuskCoverage: true},
		},
		ServerInfo: protocol.ServerInfo{Name: ServerName, Version: ServerVersion},
	})
}

func (s *Server) applyConfig(f *folder, cfg *config.Config) {
	f.cfg.Store(cfg)
	f.session.SetConfig(cfg)
	f.composerHover.SetEnabled(cfg.Composer.Hover.Enable)
	f.composerHover.SetOpenOnDefinition(cfg.Composer.OpenOnDefinition)
	if s.clientSupportsShowDocument {
		return
	}
	if cfg.PHPManualOpenOnDefinition {
		s.manualFlagWarnedOnce.Do(func() {
			s.sendNotification("window/logMessage", map[string]interface{}{
				"type":    protocol.MessageTypeWarning,
				"message": "PHP LSP: php_manual_open_on_definition is enabled but the client does not advertise window/showDocument support; feature disabled",
			})
		})
	}
	if cfg.Composer.OpenOnDefinition {
		s.composerOpenFlagWarnedOnce.Do(func() {
			s.sendNotification("window/logMessage", map[string]interface{}{
				"type":    protocol.MessageTypeWarning,
				"message": "PHP LSP: composer.openOnDefinition is enabled but the client does not advertise window/showDocument support; feature disabled",
			})
		})
	}
}

func (s *Server) resolveBuiltinProfile(root string, cfg *config.Config) symbols.BuiltinProfile {
	timeout := time.Duration(cfg.PHPDetectTimeoutMs) * time.Millisecond
	profile, _ := workspace.ResolveBuiltinProfileWithConfig(root, cfg.PHPBinary, timeout, cfg, s.logInfo)
	return profile
}

func (s *Server) logInfo(msg string) {
	s.sendNotification("window/logMessage", map[string]interface{}{
		"type":    protocol.MessageTypeInfo,
		"message": msg,
	})
}

func (s *Server) handleInitialized(msg *jsonRPCMessage) {
	f := s.mainFolder()
	f.index().SetClassLoader(f.workspace.ClassLoader())
	var indexWg sync.WaitGroup
	indexWg.Add(2)
	stopProgress := s.reportIndexing(f, "Indexing", true)
	s.goSafe("indexWorkspace", func() {
		defer indexWg.Done()
		indexed := f.workspace.IndexWorkspace()
		f.workspace.AnalyzeModelClasses()
		s.sendNotification("window/logMessage", map[string]interface{}{"type": protocol.MessageTypeInfo, "message": fmt.Sprintf("PHP LSP: Indexed %d files (%s framework)", indexed.Count, f.workspace.Framework)})
		if indexed.Truncated {
			s.sendNotification("window/logMessage", map[string]interface{}{"type": protocol.MessageTypeWarning, "message": "PHP LSP: " + workspace.MaxIndexFilesWarning(f.config().MaxIndexFiles)})
		}
	})
	s.goSafe("indexComposerDeps", func() {
		defer indexWg.Done()
		vendorCount := f.workspace.IndexComposerDependencies()
		if vendorCount > 0 {
			s.sendNotification("window/logMessage", map[string]interface{}{"type": protocol.MessageTypeInfo, "message": fmt.Sprintf("PHP LSP: Indexed %d vendor files", vendorCount)})
		}
	})
	s.goSafe("postIndexSettle", func() {
		indexWg.Wait()
		stopProgress()
		// A template list read while vendor was being indexed lacks the
		// bundles whose classes weren't indexed yet.
		f.workspace.SymfonyTemplates.Invalidate()
		// Shopware's entity repositories are typed from the index, so they
		// are read before it is reported ready (tens of milliseconds).
		f.workspace.ScanShopwareEntities()
		f.index().MarkReady()
		close(f.indexed)
		s.logInfo("PHP LSP: Index ready")
		s.republishOpenDocuments(f)
		if s.clientRefreshesTokens {
			s.sendServerRequest("workspace/semanticTokens/refresh", nil)
		}
		close(f.settled)
		releaseMemory()
	})
	s.watchFiles(f)
	s.syncFormatting(f)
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
		s.goSafe("laravelRoutes.ScanWorkspace", func() {
			_ = f.workspace.ScanRoutes()
			f.workspace.ScanAuthorization()
		})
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
		// Message handlers and hook implementations count in lenses.
		s.refreshCodeLenses()
	})
}
