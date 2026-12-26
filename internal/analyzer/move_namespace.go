package analyzer

import (
	"context"

	"github.com/Tusk-PHP/lsp/internal/composer"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// GetFileNamespace returns the FQN of the primary type in a file (see
// primaryTypeName), or the namespace if no named type exists.
func (a *Analyzer) GetFileNamespace(uri, source string) string {
	file := sourcectx.IndexedFile(a.index, uri, source)
	if file == nil {
		return ""
	}
	name := primaryTypeName(file)
	if name == "" {
		return file.Namespace
	}
	if file.Namespace == "" {
		return name
	}
	return file.Namespace + "\\" + name
}

// primaryTypeName returns the name of a file's primary type: its first class,
// else its first interface, enum or trait, in that order. It is "" when the
// file declares none.
func primaryTypeName(file *parser.FileNode) string {
	if len(file.Classes) > 0 {
		return file.Classes[0].Name
	}
	if len(file.Interfaces) > 0 {
		return file.Interfaces[0].Name
	}
	if len(file.Enums) > 0 {
		return file.Enums[0].Name
	}
	if len(file.Traits) > 0 {
		return file.Traits[0].Name
	}
	return ""
}

// MoveToNamespace moves the types of a file to a new namespace, updating the
// namespace declaration and the references across the workspace, and
// computing the file's new path from the PSR-4 autoload mappings. Once ctx is
// done the workspace scan stops taking files, and the edit isn't complete.
func (a *Analyzer) MoveToNamespace(ctx context.Context, uri, source, targetNS string, autoloadEntries []composer.AutoloadEntry, readDocument func(string) string) *protocol.WorkspaceEdit {
	file := sourcectx.IndexedFile(a.index, uri, source)
	if file == nil {
		return nil
	}
	typeName := primaryTypeName(file)
	if typeName == "" || file.Namespace == "" {
		return nil
	}
	moves := newClassMoves()
	moves.add(uri, fileClass{file.Namespace, typeName}, fileClass{targetNS, typeName}, classLikeNames(file))
	edit := &protocol.WorkspaceEdit{Changes: a.moveClasses(ctx, moves, readDocument)}

	newPath := composer.FQNToPath(targetNS+"\\"+typeName, autoloadEntries)
	if newPath != "" {
		if oldPath, err := symbols.URIToPath(uri); err == nil && newPath != oldPath {
			edit.DocumentChanges = append(edit.DocumentChanges, protocol.DocumentChange{
				RenameFile: &protocol.RenameFile{
					Kind:   "rename",
					OldURI: uri,
					NewURI: symbols.PathToURI(newPath),
				},
			})
		}
	}

	return edit
}
