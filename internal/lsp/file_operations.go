package lsp

import (
	"context"

	"github.com/Tusk-PHP/lsp/internal/composer"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// fileOperations are the file operations the server asks to hear about.
func fileOperations() *protocol.FileOperationOptions {
	files := protocol.FileOperationFilter{Pattern: protocol.FileOperationPattern{Glob: "**/*.php", Matches: "file"}}
	folders := protocol.FileOperationFilter{Pattern: protocol.FileOperationPattern{Glob: "**/*", Matches: "folder"}}
	renames := &protocol.FileOperationRegistrationOptions{Filters: []protocol.FileOperationFilter{files, folders}}
	return &protocol.FileOperationOptions{WillRename: renames, DidRename: renames}
}

// handleWillRenameFiles answers with the edit that keeps the renamed files'
// classes, and the references to them, in step with their new paths. It
// waits for the index, so no reference is missed.
func (s *Server) handleWillRenameFiles(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.RenameFilesParams](msg)
	if !ok {
		return
	}
	s.answerCancellable(msg, func(ctx context.Context) (any, *rpcError) {
		select {
		case <-s.indexed:
		case <-ctx.Done():
			return nil, nil
		}
		autoload := composer.GetAutoloadPaths(s.rootPath)
		return s.positions().workspaceEditOut(s.analyzer.RenameFiles(ctx, params.Files, autoload, s.openDocumentReader())), nil
	})
}

func (s *Server) handleDidRenameFiles(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.RenameFilesParams](msg)
	if !ok {
		return
	}
	var paths []string
	for _, file := range params.Files {
		for _, uri := range []string{file.OldURI, file.NewURI} {
			if path, err := symbols.URIToPath(uri); err == nil {
				paths = append(paths, path)
			}
		}
	}
	s.queueRefresh(paths, false)
}
