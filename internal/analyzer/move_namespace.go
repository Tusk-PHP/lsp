package analyzer

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/composer"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// GetFileNamespace returns the FQN of the primary class/interface/enum in a file,
// or the namespace if no named type exists.
func (a *Analyzer) GetFileNamespace(uri, source string) string {
	file := sourcectx.IndexedFile(a.index, uri, source)
	if file == nil {
		return ""
	}
	ns := file.Namespace
	for _, cls := range file.Classes {
		if ns != "" {
			return ns + "\\" + cls.Name
		}
		return cls.Name
	}
	for _, iface := range file.Interfaces {
		if ns != "" {
			return ns + "\\" + iface.Name
		}
		return iface.Name
	}
	for _, en := range file.Enums {
		if ns != "" {
			return ns + "\\" + en.Name
		}
		return en.Name
	}
	return ns
}

// MoveToNamespace moves the primary type in a file to a new namespace, updating
// the namespace declaration, all use imports across the workspace, FQN references,
// and computing the new file path per PSR-4 autoload mappings.
func (a *Analyzer) MoveToNamespace(uri, source, targetNS string, autoloadEntries []composer.AutoloadEntry, readDocument func(string) string) *protocol.WorkspaceEdit {
	file := sourcectx.IndexedFile(a.index, uri, source)
	if file == nil {
		return nil
	}

	oldNS := file.Namespace

	// Find the primary type name
	typeName := ""
	for _, cls := range file.Classes {
		typeName = cls.Name
		break
	}
	if typeName == "" {
		for _, iface := range file.Interfaces {
			typeName = iface.Name
			break
		}
	}
	if typeName == "" {
		for _, en := range file.Enums {
			typeName = en.Name
			break
		}
	}
	if typeName == "" {
		for _, tr := range file.Traits {
			typeName = tr.Name
			break
		}
	}
	if typeName == "" || oldNS == "" {
		return nil
	}

	oldFQN := oldNS + "\\" + typeName
	newFQN := targetNS + "\\" + typeName

	edit := &protocol.WorkspaceEdit{
		Changes: make(map[string][]protocol.TextEdit),
	}

	// 1. Update namespace declaration in the source file
	lines := strings.Split(source, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "namespace ") {
			// Find "namespace OldNS" and replace with "namespace NewNS"
			nsStart := strings.Index(line, "namespace ") + len("namespace ")
			nsEnd := nsStart
			for nsEnd < len(line) && line[nsEnd] != ';' && line[nsEnd] != ' ' && line[nsEnd] != '{' {
				nsEnd++
			}
			edit.Changes[uri] = append(edit.Changes[uri], protocol.TextEdit{
				Range: protocol.Range{
					Start: protocol.Position{Line: i, Character: nsStart},
					End:   protocol.Position{Line: i, Character: nsEnd},
				},
				NewText: targetNS,
			})
			break
		}
	}

	// 2. Update all references across the workspace
	//
	// We need to handle several reference patterns:
	//   a) Direct import:  use App\Http\Controllers\CategoryController;
	//   b) FQN reference:  \App\Http\Controllers\CategoryController::class
	//   c) Namespace import + partial ref:  use App\Http\Controllers;
	//      then  Controllers\CategoryController::class
	//   d) Parent namespace import:  use App\Http;
	//      then  Http\Controllers\CategoryController::class
	//
	// For (c) and (d), we need to compute the relative path change.
	// Old: App\Http\Controllers\CategoryController
	// New: App\Http\Controllers\Api\CategoryController
	// If a file imports "use App\Http\Controllers;" (alias "Controllers"),
	// then "Controllers\CategoryController" must become "Controllers\Api\CategoryController"

	allURIs := a.index.GetAllFileURIs()
	for _, fileURI := range allURIs {
		if fileURI == uri {
			continue // Skip the source file (namespace already updated above)
		}
		var fileSource string
		if readDocument != nil {
			fileSource = readDocument(fileURI)
		} else {
			fileSource = a.readFileFromDisk(fileURI)
		}
		if fileSource == "" {
			continue
		}

		fileFile := parser.ParseFileIn(fileSource, a.index.GrammarOf(fileURI))
		fileLines := strings.Split(fileSource, "\n")
		var fileEdits []protocol.TextEdit

		// Build a map of partial reference patterns from this file's use statements.
		// For each use statement that imports a parent namespace of the old FQN,
		// compute what the old partial reference looks like and what it should become.
		type partialRef struct {
			oldRef string // e.g. "Controllers\CategoryController"
			newRef string // e.g. "Controllers\Api\CategoryController"
		}
		var partials []partialRef

		if fileFile != nil {
			for _, u := range fileFile.Uses {
				// Check if this use statement imports a prefix of the old FQN
				// e.g. use App\Http\Controllers; (FullName = "App\Http\Controllers", Alias = "Controllers")
				if oldFQN == u.FullName {
					// Direct import of the exact class — handled below in (a)
					continue
				}
				if strings.HasPrefix(oldFQN, u.FullName+"\\") {
					// This use statement imports a parent namespace
					// The remainder after the imported namespace is the partial reference
					remainder := strings.TrimPrefix(oldFQN, u.FullName+"\\")
					oldPartial := u.Alias + "\\" + remainder

					newRemainder := strings.TrimPrefix(newFQN, u.FullName+"\\")
					if strings.HasPrefix(newFQN, u.FullName+"\\") {
						// New FQN still shares the same prefix — just update the remainder
						newPartial := u.Alias + "\\" + newRemainder
						partials = append(partials, partialRef{oldRef: oldPartial, newRef: newPartial})
					} else {
						// New FQN has a completely different prefix — the partial ref
						// becomes invalid; the use statement itself needs updating.
						// This is handled by the FQN replacement below.
					}
				}
			}
		}

		for i, line := range fileLines {
			trimmed := strings.TrimSpace(line)

			// (a) Direct import: "use OldFQN;" or "use OldFQN as Alias;"
			if strings.HasPrefix(trimmed, "use ") && strings.Contains(line, oldFQN) {
				idx := strings.Index(line, oldFQN)
				if idx >= 0 {
					fileEdits = append(fileEdits, protocol.TextEdit{
						Range: protocol.Range{
							Start: protocol.Position{Line: i, Character: idx},
							End:   protocol.Position{Line: i, Character: idx + len(oldFQN)},
						},
						NewText: newFQN,
					})
					continue
				}
			}

			// (b) Fully-qualified references: \OldFQN
			fqnWithSlash := "\\" + oldFQN
			newFQNWithSlash := "\\" + newFQN
			offset := 0
			for {
				idx := strings.Index(line[offset:], fqnWithSlash)
				if idx < 0 {
					break
				}
				col := offset + idx
				end := col + len(fqnWithSlash)
				if end < len(line) && resolve.IsWordChar(line[end]) {
					offset = end
					continue
				}
				fileEdits = append(fileEdits, protocol.TextEdit{
					Range: protocol.Range{
						Start: protocol.Position{Line: i, Character: col},
						End:   protocol.Position{Line: i, Character: end},
					},
					NewText: newFQNWithSlash,
				})
				offset = end
			}

			// (c) Partial namespace references: Controllers\CategoryController
			for _, pr := range partials {
				offset := 0
				for {
					idx := strings.Index(line[offset:], pr.oldRef)
					if idx < 0 {
						break
					}
					col := offset + idx
					end := col + len(pr.oldRef)
					// Word boundary check before (should not be preceded by another word char)
					if col > 0 && resolve.IsWordChar(line[col-1]) {
						offset = end
						continue
					}
					// Word boundary check after
					if end < len(line) && resolve.IsWordChar(line[end]) {
						offset = end
						continue
					}
					fileEdits = append(fileEdits, protocol.TextEdit{
						Range: protocol.Range{
							Start: protocol.Position{Line: i, Character: col},
							End:   protocol.Position{Line: i, Character: end},
						},
						NewText: pr.newRef,
					})
					offset = end
				}
			}
		}

		if len(fileEdits) > 0 {
			edit.Changes[fileURI] = fileEdits
		}
	}

	// 3. Compute file move via PSR-4
	newPath := composer.FQNToPath(newFQN, autoloadEntries)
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
