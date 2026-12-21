package analyzer

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/composer"
	"github.com/Tusk-PHP/lsp/internal/indexing"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/token"
)

const phpExt = ".php"

// RenameFiles is the edit that goes with renaming or moving PHP files and
// folders, before the editor does it: each class named after its file gets
// the name and namespace its new path gives under PSR-4, and the references
// to it across the workspace follow. A file whose class or namespace didn't
// match its old path, or whose new path gives no valid class name, is left
// alone. It returns nil when nothing changes or ctx is done.
func (a *Analyzer) RenameFiles(ctx context.Context, renames []protocol.FileRename, autoload []composer.AutoloadEntry, readDocument func(string) string) *protocol.WorkspaceEdit {
	moves := newClassMoves()
	for _, rename := range renames {
		oldPath, oldErr := symbols.URIToPath(rename.OldURI)
		newPath, newErr := symbols.URIToPath(rename.NewURI)
		if oldErr != nil || newErr != nil {
			continue
		}
		oldPath, newPath = filepath.Clean(oldPath), filepath.Clean(newPath)
		if filepath.Ext(oldPath) == phpExt {
			a.moveFile(moves, rename.OldURI, oldPath, newPath, autoload, readDocument)
			continue
		}
		for _, uri := range a.index.FilesUnder(oldPath) {
			if path, err := symbols.URIToPath(uri); err == nil {
				a.moveFile(moves, uri, path, newPath+strings.TrimPrefix(path, oldPath), autoload, readDocument)
			}
		}
	}
	changes := a.moveClasses(ctx, moves, readDocument)
	if len(changes) == 0 || ctx.Err() != nil {
		return nil
	}
	return &protocol.WorkspaceEdit{Changes: changes}
}

// moveFile adds to moves what renaming the file at oldPath to newPath does
// to the classes it declares.
func (a *Analyzer) moveFile(moves *classMoves, uri, oldPath, newPath string, autoload []composer.AutoloadEntry, readDocument func(string) string) {
	if oldPath == newPath || filepath.Ext(newPath) != phpExt || indexing.IsBlade(uri) {
		return
	}
	from := classAt(oldPath, autoload)
	to := classAt(newPath, autoload)
	if from.namespace == "" || to.namespace == "" || !ValidClassName(to.namespace+`\`+to.name) {
		return
	}
	source := a.projectSource(uri, readDocument)
	if source == "" {
		return
	}
	file := sourcectx.IndexedFile(a.index, uri, source)
	declared := false
	names := classLikeNames(file)
	for _, fqn := range names {
		declared = declared || fqn == from.namespace+`\`+from.name
	}
	if !declared {
		return
	}
	moves.add(uri, from, to, names)
}

// fileClass is the class a file's path gives under PSR-4.
type fileClass struct {
	namespace, name string
}

func classAt(path string, autoload []composer.AutoloadEntry) fileClass {
	return fileClass{namespace: composer.PathToNamespace(path, autoload), name: strings.TrimSuffix(filepath.Base(path), phpExt)}
}

// classLikeNames are the fully qualified names of the classes, interfaces,
// traits and enums file declares.
func classLikeNames(file *parser.FileNode) []string {
	if file == nil {
		return nil
	}
	var names []string
	for _, c := range file.Classes {
		names = append(names, classLikeNodeFQN(file.Namespace, c.FullName, c.Name))
	}
	for _, i := range file.Interfaces {
		names = append(names, classLikeNodeFQN(file.Namespace, i.FullName, i.Name))
	}
	for _, t := range file.Traits {
		names = append(names, classLikeNodeFQN(file.Namespace, t.FullName, t.Name))
	}
	for _, e := range file.Enums {
		names = append(names, classLikeNodeFQN(file.Namespace, e.FullName, e.Name))
	}
	return names
}

// typeNames are the names PHP keeps for types without making them keywords.
var typeNames = map[string]bool{
	"bool": true, "false": true, "float": true, "int": true, "iterable": true, "mixed": true, "never": true,
	"null": true, "object": true, "parent": true, "self": true, "string": true, "true": true, "void": true,
}

// ValidClassName reports whether PHP lets a class have the fully qualified
// name fqn: every segment is an identifier and none is a keyword.
func ValidClassName(fqn string) bool {
	for segment := range strings.SplitSeq(fqn, `\`) {
		if segment == "" || segment[0] >= '0' && segment[0] <= '9' {
			return false
		}
		for i := range len(segment) {
			if !parser.IsIdentByte(segment[i]) {
				return false
			}
		}
		if _, keyword := token.Keyword(token.FoldName(segment)); keyword {
			return false
		}
	}
	return !typeNames[token.FoldName(shortName(fqn))]
}

// shortName is the last segment of a class name.
func shortName(fqn string) string {
	return fqn[strings.LastIndexByte(fqn, '\\')+1:]
}

// projectSource is uri's open text, else the source the index keeps.
func (a *Analyzer) projectSource(uri string, readDocument func(string) string) string {
	if readDocument != nil {
		if source := readDocument(uri); source != "" {
			return source
		}
	}
	return a.index.GetFileSource(uri)
}
