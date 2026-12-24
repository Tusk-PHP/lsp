package lsp

import (
	"strings"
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
	roots := workspaceRoots(params.InitializeParams)
	s.logger.Printf("Initializing for workspace: %s", strings.Join(roots, ", "))
	s.initOptions = params.InitializationOptions.settings()
	s.encoding = document.Negotiate(params.Capabilities.General.PositionEncodings)
	s.clientSupportsShowDocument = params.Capabilities.Window.ShowDocument.Support
	s.clientWatchesFiles = params.Capabilities.Workspace.DidChangeWatchedFiles.DynamicRegistration
	s.clientAppliesEdits = params.Capabilities.Workspace.ApplyEdit
	s.clientRefreshesTokens = params.Capabilities.Workspace.SemanticTokens.RefreshSupport
	s.clientRefreshesLenses = params.Capabilities.Workspace.CodeLens.RefreshSupport
	s.clientPullsDiagnostics = params.Capabilities.TextDocument.Diagnostic != nil && params.Capabilities.Workspace.Diagnostics.RefreshSupport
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
	s.openFolders(roots)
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
			CodeActionProvider:         &protocol.CodeActionOptions{CodeActionKinds: protocol.CodeActionKinds()},
			ExecuteCommandProvider:     &protocol.ExecuteCommandOptions{Commands: protocol.Commands()},
			InlayHintProvider:          &protocol.InlayHintOptions{ResolveProvider: false},
			SelectionRangeProvider:     true,
			CallHierarchyProvider:      true,
			CodeLensProvider:           &protocol.CodeLensOptions{ResolveProvider: true},
			SemanticTokensProvider: &protocol.SemanticTokensOptions{
				Legend: SemanticTokensLegend,
				Full:   protocol.SemanticTokensFullOptions{Delta: true},
				Range:  true,
			},
			DiagnosticProvider:         s.diagnosticOptions(),
			DocumentFormattingProvider: !s.clientRegistersFormatting && s.canFormat(),
			Workspace: &protocol.WorkspaceCapabilities{
				WorkspaceFolders: &protocol.WorkspaceFoldersOptions{Supported: true, ChangeNotifications: true},
				FileOperations:   s.fileOperations(),
			},
			Experimental: &protocol.ExperimentalCapabilities{TuskCoverage: true},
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
	s.indexFolders(s.allFolders())
	s.watchFiles()
	s.syncFormatting()
}
