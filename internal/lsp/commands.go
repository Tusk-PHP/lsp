package lsp

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/Tusk-PHP/lsp/internal/composer"
	"github.com/Tusk-PHP/lsp/internal/introspect"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func (s *Server) handleExecuteCommand(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.ExecuteCommandParams](msg)
	if !ok {
		return
	}
	switch params.Command {
	case protocol.CommandCopyNamespace:
		uri, ok := s.commandURI(msg, params, 0)
		if !ok {
			return
		}
		s.sendResponse(msg.ID, s.folderFor(uri).session.Analyzer().GetFileNamespace(uri, s.getDocument(uri)))
	case protocol.CommandNamespaceForPath:
		uri, ok := s.commandURI(msg, params, 0)
		if !ok {
			return
		}
		path, err := symbols.URIToPath(uri)
		if err != nil {
			s.sendError(msg.ID, codeInvalidParams, err.Error())
			return
		}
		autoload := composer.GetAutoloadPaths(s.folderFor(uri).root)
		s.sendResponse(msg.ID, composer.PathToNamespace(path, autoload))
	case protocol.CommandMoveToNamespace:
		uri, ok := s.commandURI(msg, params, 0)
		if !ok {
			return
		}
		targetNS, ok := s.commandArg[string](msg, params, 1)
		if !ok {
			return
		}
		f := s.folderFor(uri)
		autoload := composer.GetAutoloadPaths(f.root)
		source := s.getDocument(uri)
		p := s.positions()
		// It scans the project, as a rename does.
		s.answerRename(msg, bladeRequest{folder: f, uri: uri, source: source, template: source}, p, func(ctx context.Context, read func(string) string) (*protocol.WorkspaceEdit, error) {
			readClosed := s.movedClassReader(p)
			return f.session.Analyzer().MoveToNamespace(ctx, uri, source, targetNS, autoload, func(uri string) string {
				if text := read(uri); text != "" {
					return text
				}
				return readClosed(uri)
			}), nil
		})
	case protocol.CommandCreateObject:
		dirURI, ok := s.commandURI(msg, params, 0)
		if !ok {
			return
		}
		kind, ok := s.commandArg[string](msg, params, 1)
		if !ok {
			return
		}
		name, ok := s.commandArg[string](msg, params, 2)
		if !ok {
			return
		}
		autoload := composer.GetAutoloadPaths(s.folderFor(dirURI).root)
		edit := buildCreateObjectEdit(dirURI, kind, name, autoload)
		if edit != nil {
			s.ownSkeletons.Store(edit.DocumentChanges[0].CreateFile.URI, struct{}{})
		}
		s.sendResponse(msg.ID, edit)
	case protocol.CommandCopyReference:
		uri, ok := s.commandURI(msg, params, 0)
		if !ok {
			return
		}
		position, ok := s.commandArg[protocol.Position](msg, params, 1)
		if !ok {
			return
		}
		source := s.getDocument(uri)
		s.sendResponse(msg.ID, s.folderFor(uri).session.Analyzer().CopyReference(uri, source, s.positionsOf(uri, source).posIn(uri, position)))
	case protocol.CommandDebugDocument:
		uri, ok := s.commandURI(msg, params, 0)
		if !ok {
			return
		}
		text := s.debugDocument(uri)
		s.sendResponse(msg.ID, text)
		s.sendNotification("window/logMessage", map[string]interface{}{
			"type":    protocol.MessageTypeInfo,
			"message": text,
		})
		s.sendNotification("window/showMessage", map[string]interface{}{
			"type":    protocol.MessageTypeInfo,
			"message": "Tusk PHP: parsed-state dump written to the language server logs.",
		})
	default:
		s.sendError(msg.ID, codeMethodNotFound, fmt.Sprintf("Unknown command: %s", params.Command))
	}
}

func (s *Server) commandArg[T any](msg *jsonRPCMessage, params protocol.ExecuteCommandParams, i int) (T, bool) {
	var arg T
	if i >= len(params.Arguments) {
		s.rejectParams(msg, fmt.Errorf("%s takes argument %d, got %d arguments", params.Command, i+1, len(params.Arguments)))
		return arg, false
	}
	if err := json.Unmarshal(params.Arguments[i], &arg); err != nil {
		s.rejectParams(msg, fmt.Errorf("%s argument %d: %w", params.Command, i+1, err))
		return arg, false
	}
	return arg, true
}

func (s *Server) commandURI(msg *jsonRPCMessage, params protocol.ExecuteCommandParams, i int) (string, bool) {
	uri, ok := s.commandArg[string](msg, params, i)
	return symbols.CanonicalURI(uri), ok
}

func (s *Server) debugDocument(uri string) string {
	f := s.folderFor(uri)
	source := s.getDocument(uri)
	_, inBuffer := s.docs.Text(uri)
	bufferState := "disk"
	if inBuffer {
		bufferState = "live-buffer"
	}

	v := introspect.ParseVerbosity(f.config().Introspection.Verbosity)
	profile := f.workspace.Profile()

	in := introspect.Input{
		URI:           uri,
		Source:        source,
		Index:         f.index(),
		Container:     f.workspace.Container,
		Framework:     f.workspace.Framework,
		ServerVersion: ServerVersion,
		Profile:       introspect.FormatProfile(profile.PHPVersion, profile.Extensions),
		BufferState:   bufferState,
		Diagnostics:   f.analysis.NativeFindings(uri, source),
		Verbosity:     v,
	}
	return introspect.Render(introspect.Document(in), v)
}
