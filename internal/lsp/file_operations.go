package lsp

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Tusk-PHP/lsp/internal/analyzer"
	"github.com/Tusk-PHP/lsp/internal/composer"
	"github.com/Tusk-PHP/lsp/internal/indexing"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/lexer"
	"github.com/Tusk-PHP/parser/token"
)

// fileOperations are the file operations the server asks to hear about.
func (s *Server) fileOperations() *protocol.FileOperationOptions {
	files := protocol.FileOperationFilter{Pattern: protocol.FileOperationPattern{Glob: "**/*.php", Matches: "file"}}
	folders := protocol.FileOperationFilter{Pattern: protocol.FileOperationPattern{Glob: "**/*", Matches: "folder"}}
	renames := &protocol.FileOperationRegistrationOptions{Filters: []protocol.FileOperationFilter{files, folders}}
	ops := &protocol.FileOperationOptions{WillRename: renames, DidRename: renames}
	if s.clientAppliesEdits {
		ops.DidCreate = &protocol.FileOperationRegistrationOptions{Filters: []protocol.FileOperationFilter{files}}
	}
	return ops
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
		changes := map[string][]protocol.TextEdit{}
		p := s.positions()
		read := s.movedClassReader(p)
		for f, files := range s.renamesByFolder(params.Files) {
			select {
			case <-f.indexed:
			case <-f.closed:
				continue
			case <-ctx.Done():
				return nil, nil
			}
			edit := f.session.Analyzer().RenameFiles(ctx, files, composer.GetAutoloadPaths(f.root), read)
			if edit == nil {
				continue
			}
			for uri, edits := range edit.Changes {
				for _, e := range edits {
					// A folder inside another one indexes the same files.
					if !slices.Contains(changes[uri], e) {
						changes[uri] = append(changes[uri], e)
					}
				}
			}
		}
		if len(changes) == 0 {
			return nil, nil
		}
		return p.workspaceEditOut(&protocol.WorkspaceEdit{Changes: changes}), nil
	})
}

// renamesByFolder are files by the folder that answers for their old path.
func (s *Server) renamesByFolder(files []protocol.FileRename) map[*folder][]protocol.FileRename {
	byFolder := map[*folder][]protocol.FileRename{}
	for _, file := range files {
		f := s.folderFor(file.OldURI)
		byFolder[f] = append(byFolder[f], file)
	}
	return byFolder
}

func (s *Server) handleDidRenameFiles(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.RenameFilesParams](msg)
	if !ok {
		return
	}
	for _, file := range params.Files {
		for _, uri := range []string{file.OldURI, file.NewURI} {
			if path, err := symbols.URIToPath(uri); err == nil {
				for _, f := range s.foldersWith(uri) {
					s.queueRefresh(f, []string{path}, false)
				}
			}
		}
	}
}

// handleDidCreateFiles writes a class skeleton into each new, empty class
// file. The file has to exist first, so this can't be the answer to
// workspace/willCreateFiles.
func (s *Server) handleDidCreateFiles(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.CreateFilesParams](msg)
	if !ok || !s.clientAppliesEdits {
		return
	}
	s.goSafe(msg.Method, func() {
		for _, file := range params.Files {
			f := s.folderFor(file.URI)
			select {
			case <-f.indexed:
			case <-f.closed:
				continue
			}
			if _, own := s.ownSkeletons.LoadAndDelete(file.URI); own {
				continue
			}
			skeleton := f.newFileSkeleton(file.URI, composer.GetAutoloadPaths(f.root))
			if skeleton == "" || !s.isEmptyFile(file.URI) {
				continue
			}
			s.sendServerRequest("workspace/applyEdit", protocol.ApplyWorkspaceEditParams{
				Label: "Create class",
				Edit:  protocol.WorkspaceEdit{Changes: map[string][]protocol.TextEdit{file.URI: {{NewText: skeleton}}}},
			})
		}
	})
}

// isEmptyFile reports whether the file at uri exists with no text, as the
// editor has it when it is open.
func (s *Server) isEmptyFile(uri string) bool {
	text, open := s.docs.Text(uri)
	if !open {
		var err error
		if text, err = symbols.ReadURIText(uri); err != nil {
			return false
		}
	}
	return text == ""
}

// newFileSkeleton is the class a new file at uri starts with, "" for a file
// that isn't a class's: one outside the project's PSR-4 roots or in vendor,
// a Blade view, or one whose name isn't a class name in PSR-4 projects'
// style, which starts with a capital (`config/app.php`, `routes/web.php`
// and `helpers.php` don't, even under a root).
func (f *folder) newFileSkeleton(uri string, autoload []composer.AutoloadEntry) string {
	path, err := symbols.URIToPath(uri)
	if err != nil || indexing.IsBlade(uri) {
		return ""
	}
	name, isPHP := strings.CutSuffix(filepath.Base(path), ".php")
	if first, _ := utf8.DecodeRuneInString(name); !isPHP || !unicode.IsUpper(first) {
		return ""
	}
	namespace := composer.PathToNamespace(path, autoload)
	if namespace == "" || !analyzer.ValidClassName(namespace+`\`+name) || strings.HasPrefix(path, filepath.Join(f.root, "vendor")+string(filepath.Separator)) {
		return ""
	}
	return renderSkeleton(namespace, "class", name, f.neighboursUseStrictTypes(path))
}

// strictTypesSample is how many files neighboursUseStrictTypes reads.
const strictTypesSample = 20

// neighboursUseStrictTypes reports whether most of the project's files
// nearest to path, in its folder or the closest one above that has any,
// declare strict types.
func (f *folder) neighboursUseStrictTypes(path string) bool {
	self := symbols.PathToURI(path)
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		uris := slices.DeleteFunc(f.index().FilesUnder(dir), func(uri string) bool {
			return uri == self || indexing.IsBlade(uri) || f.index().IsVendorFile(uri)
		})
		if len(uris) > 0 {
			slices.Sort(uris)
			uris = uris[:min(len(uris), strictTypesSample)]
			strict := 0
			for _, uri := range uris {
				if declaresStrictTypes(f.index().GetFileSource(uri)) {
					strict++
				}
			}
			return strict*2 > len(uris)
		}
		if dir == filepath.Clean(f.root) || dir == filepath.Dir(dir) {
			return false
		}
	}
}

// declaresStrictTypes reports whether source starts with
// `declare(strict_types=1)`.
func declaresStrictTypes(source string) bool {
	tokens := lexer.Significant(lexer.LexSource(source, token.Latest))
	i := slices.IndexFunc(tokens, func(t lexer.Token) bool { return t.Kind == token.Declare })
	if i < 0 || i > 1 || len(tokens) < i+5 {
		return false
	}
	return token.EqualFold(tokens[i+2].Text(source), "strict_types") && tokens[i+4].Text(source) == "1"
}
