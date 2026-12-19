package workspace

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/indexing"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

func (ws *Bootstrapped) rescope(old, next *settings, editorOwns func(path string) bool, out *Refreshed) error {
	before, _ := indexing.Scope(ws.RootPath, ws.Sources, old.exclude, old.config.MaxIndexFiles)
	after, counted := indexing.Scope(ws.RootPath, ws.Sources, next.exclude, next.config.MaxIndexFiles)
	ws.projectFiles.Rescope(next.config.MaxIndexFiles, counted)
	kept := make(map[string]struct{}, len(after))
	for _, path := range after {
		kept[path] = struct{}{}
	}
	was := make(map[string]struct{}, len(before))
	var errs []error
	// The models whose casts read a class that comes into scope or leaves
	// it, refreshed once the scope is settled: this runs in the background.
	var castDependents []string
	for _, path := range before {
		was[path] = struct{}{}
		uri := symbols.PathToURI(path)
		if _, stays := kept[path]; stays || editorOwns(path) || !ws.Index.HasFile(uri) || ws.composerLoads(path) {
			continue
		}
		castDependents = append(castDependents, ws.RemoveFile(uri)...)
		out.Files = append(out.Files, uri)
	}
	for _, path := range after {
		uri := symbols.PathToURI(path)
		if _, stayed := was[path]; stayed || editorOwns(path) || ws.Index.HasFile(uri) {
			continue
		}
		content, err := textpos.ReadText(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("index %s: %w", path, err))
			out.Failed = append(out.Failed, path)
			continue
		}
		castDependents = append(castDependents, ws.IndexFile(uri, content)...)
		out.Files = append(out.Files, uri)
		if editorOwns(path) {
			out.EditorOpened = append(out.EditorOpened, uri)
		}
	}
	ws.RefreshModels(notIn(castDependents, out.Files))
	return errors.Join(errs...)
}

func (ws *Bootstrapped) composerLoads(path string) bool {
	for _, entry := range ws.autoload() {
		switch {
		case entry.IsFile:
			if entry.Path == path {
				return true
			}
		case entry.IsVendor:
			if strings.HasPrefix(path, entry.Path+string(filepath.Separator)) {
				return true
			}
		}
	}
	return false
}
