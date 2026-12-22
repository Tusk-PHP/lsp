package lsp

import (
	"fmt"

	"github.com/Tusk-PHP/lsp/internal/analyzer"
)

func (s *Server) handleMessage(msg *jsonRPCMessage) {
	// Responses to server-initiated requests (e.g. window/showDocument) are
	// fire-and-forget; we drop them silently.
	if msg.Method == "" && msg.ID != nil {
		return
	}
	switch msg.Method {
	case "initialize":
		s.handleInitialize(msg)
		return
	case "exit":
		s.exitFunc(0)
		return
	}
	if s.mainFolder() == nil {
		s.rejectBeforeInitialize(msg)
		return
	}
	if msg.Method != "textDocument/didChange" {
		s.indexHeldBack()
	}
	if s.documentRequest(msg) {
		return
	}
	switch msg.Method {
	case "textDocument/diagnostic":
		s.handleDiagnostic(msg)
	case "$/cancelRequest":
		s.handleCancelRequest(msg)
	case "initialized":
		s.handleInitialized(msg)
	case "shutdown":
		s.shutdown = true
		s.cancelAllDiagnostics()
		for _, f := range s.allFolders() {
			f.close()
		}
		s.sendResponse(msg.ID, nil)
	case "textDocument/didOpen":
		s.handleDidOpen(msg)
	case "textDocument/didChange":
		s.handleDidChange(msg)
	case "textDocument/didClose":
		s.handleDidClose(msg)
	case "textDocument/didSave":
		s.handleDidSave(msg)
	case "workspace/didChangeWorkspaceFolders":
		s.handleDidChangeWorkspaceFolders(msg)
	case "workspace/didChangeWatchedFiles":
		s.handleDidChangeWatchedFiles(msg)
	case "workspace/didCreateFiles":
		s.handleDidCreateFiles(msg)
	case "workspace/willRenameFiles":
		s.handleWillRenameFiles(msg)
	case "workspace/didRenameFiles":
		s.handleDidRenameFiles(msg)
	case "workspace/didChangeConfiguration":
		s.handleDidChangeConfiguration(msg)
	case "textDocument/completion":
		s.handleCompletion(msg)
	case "completionItem/resolve":
		s.handleCompletionResolve(msg)
	case "textDocument/hover":
		s.handleHover(msg)
	case "textDocument/definition":
		s.handleDefinition(msg)
	case "textDocument/prepareTypeHierarchy":
		s.handlePrepareTypeHierarchy(msg)
	case "typeHierarchy/supertypes":
		s.handleTypeHierarchyRelations(msg, (*analyzer.Analyzer).Supertypes)
	case "typeHierarchy/subtypes":
		s.handleTypeHierarchyRelations(msg, (*analyzer.Analyzer).Subtypes)
	case "textDocument/prepareCallHierarchy":
		s.handlePrepareCallHierarchy(msg)
	case "callHierarchy/incomingCalls":
		s.handleIncomingCalls(msg)
	case "callHierarchy/outgoingCalls":
		s.handleOutgoingCalls(msg)
	case "textDocument/codeLens":
		s.handleCodeLens(msg)
	case "codeLens/resolve":
		s.handleCodeLensResolve(msg)
	case "textDocument/documentLink":
		s.handleDocumentLink(msg)
	case "textDocument/declaration":
		s.handleDeclaration(msg)
	case "textDocument/typeDefinition":
		s.handleTypeDefinition(msg)
	case "textDocument/implementation":
		s.handleImplementation(msg)
	case "textDocument/references":
		s.handleReferences(msg)
	case "textDocument/documentSymbol":
		s.handleDocumentSymbol(msg)
	case "textDocument/foldingRange":
		s.handleFoldingRange(msg)
	case "textDocument/linkedEditingRange":
		s.handleLinkedEditingRange(msg)
	case "textDocument/documentHighlight":
		s.handleDocumentHighlight(msg)
	case "textDocument/signatureHelp":
		s.handleSignatureHelp(msg)
	case "textDocument/prepareRename":
		s.handlePrepareRename(msg)
	case "textDocument/rename":
		s.handleRename(msg)
	case "textDocument/codeAction":
		s.handleCodeAction(msg)
	case "textDocument/inlayHint":
		s.handleInlayHint(msg)
	case "textDocument/selectionRange":
		s.handleSelectionRange(msg)
	case "textDocument/semanticTokens/full":
		s.handleSemanticTokensFull(msg)
	case "textDocument/semanticTokens/full/delta":
		s.handleSemanticTokensDelta(msg)
	case "textDocument/semanticTokens/range":
		s.handleSemanticTokensRange(msg)
	case "textDocument/formatting":
		s.handleFormatting(msg)
	case "workspace/symbol":
		s.handleWorkspaceSymbol(msg)
	case "workspace/executeCommand":
		s.handleExecuteCommand(msg)
	case "tusk/coverageReport":
		s.handleCoverageReport(msg)
	case "tusk/fileCoverage":
		s.handleFileCoverage(msg)
	default:
		if msg.ID != nil {
			s.sendError(msg.ID, codeMethodNotFound, fmt.Sprintf("Method not found: %s", msg.Method))
		}
	}
}

func (s *Server) rejectBeforeInitialize(msg *jsonRPCMessage) {
	message := fmt.Sprintf("Server not initialized: %s arrived before initialize", msg.Method)
	s.logger.Print(message)
	s.sendError(msg.ID, codeServerNotInitialized, message)
}
