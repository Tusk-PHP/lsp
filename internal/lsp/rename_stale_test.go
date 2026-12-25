package lsp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// staleRename is a project with a declaration in one file and a use of it in
// another, renamed while that other file changes.
type staleRename struct {
	t            *testing.T
	h            *lspHarness
	declares, in string // the files' URIs
	declaration  string
	version      int
}

func newStaleRename(t *testing.T, declaration, use string) *staleRename {
	t.Helper()
	root := t.TempDir()
	r := &staleRename{t: t, h: newHarness(t), declaration: declaration}
	t.Cleanup(r.h.close)
	file := func(name, text string) string {
		path := filepath.Join(root, name)
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return symbols.PathToURI(path)
	}
	r.declares, r.in = file("declares.php", declaration), file("uses.php", use)
	r.h.readResponse(r.h.send("initialize", map[string]interface{}{"rootUri": symbols.PathToURI(root), "capabilities": map[string]interface{}{}}))
	r.h.notify("initialized", map[string]interface{}{})
	r.sync()
	<-r.h.server.folderFor(r.in).indexed
	r.open(r.declares, declaration)
	return r
}

func (r *staleRename) open(uri, text string) {
	r.version++
	r.h.notify("textDocument/didOpen", map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": uri, "languageId": "php", "version": r.version, "text": text},
	})
}

func (r *staleRename) change(uri, text string) {
	r.version++
	r.h.notify("textDocument/didChange", map[string]interface{}{
		"textDocument":   map[string]interface{}{"uri": uri, "version": r.version},
		"contentChanges": []map[string]interface{}{{"text": text}},
	})
}

func (r *staleRename) close(uri string) {
	r.h.notify("textDocument/didClose", map[string]interface{}{"textDocument": map[string]interface{}{"uri": uri}})
}

// sync returns once the server has handled every message sent so far.
func (r *staleRename) sync() {
	r.t.Helper()
	r.h.readResponse(r.h.send("tusk/noSuchMethod", nil))
}

// rename renames what needle starts with, running during once the other
// file's text has been read, and returns the response.
func (r *staleRename) rename(needle, newName string, during func()) map[string]interface{} {
	r.t.Helper()
	r.sync()
	s := r.h.server
	line, col := 0, 0
	for i, text := range strings.Split(r.declaration, "\n") {
		if c := strings.Index(text, needle); c >= 0 {
			line, col = i, c
			break
		}
	}
	req, ok := s.phpRequest(r.declares, protocol.Position{Line: line, Character: col + 1})
	if !ok {
		r.t.Fatal("no PHP to rename at the cursor")
	}
	read, release := make(chan struct{}), make(chan struct{})
	id := json.RawMessage("900")
	s.answerRename(&jsonRPCMessage{ID: &id, Method: "textDocument/rename"}, req, s.positions(), func(ctx context.Context, readDocument func(string) string) (*protocol.WorkspaceEdit, error) {
		text := readDocument(r.in)
		close(read)
		<-release
		return req.folder.session.Analyzer().Rename(ctx, req.uri, req.source, req.pos, newName, func(uri string) string {
			if uri == r.in {
				return text
			}
			return readDocument(uri)
		})
	})
	<-read
	during()
	r.sync()
	close(release)
	return r.h.readResponse(900)
}

func (r *staleRename) wantStale(what string, resp map[string]interface{}) {
	r.t.Helper()
	rpcErr, _ := resp["error"].(map[string]interface{})
	if resp["result"] != nil || rpcErr == nil || rpcErr["code"] != float64(codeContentModified) {
		r.t.Errorf("%s: got %v, want ContentModified", what, resp)
	}
}

// wantEdit checks that the response edits the file at uri with newText from
// character on line, and nothing else in it.
func (r *staleRename) wantEdit(what string, resp map[string]interface{}, uri string, line, character int, newText string) {
	r.t.Helper()
	var got struct {
		Result struct {
			Changes map[string][]protocol.TextEdit `json:"changes"`
		} `json:"result"`
	}
	raw, _ := json.Marshal(resp)
	if err := json.Unmarshal(raw, &got); err != nil {
		r.t.Fatal(err)
	}
	edits := got.Result.Changes[uri]
	if len(edits) != 1 || edits[0].NewText != newText || edits[0].Range.Start != (protocol.Position{Line: line, Character: character}) {
		r.t.Errorf("%s: got %v, want one edit at %d:%d", what, resp, line, character)
	}
}

const (
	staleClass    = "<?php\nclass StaleBox {}\n"
	staleClassUse = "<?php\n/* é */ new StaleBox();\n"
)

func TestRenameIsRefusedWhenAnotherOpenFileItEditsChanged(t *testing.T) {
	t.Parallel()
	for what, changed := range map[string]string{
		"a line inserted":   "<?php\n\n/* é */ new StaleBox();\n",
		"an emoji inserted": "<?php\n/* 😀 é */ new StaleBox();\n",
		"emptied":           "",
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			r := newStaleRename(t, staleClass, staleClassUse)
			r.open(r.in, staleClassUse)
			r.wantStale(what, r.rename("StaleBox", "Crate", func() { r.change(r.in, changed) }))
			if changed != "" {
				resp := r.rename("StaleBox", "Crate", func() {})
				line := strings.Count(changed[:strings.Index(changed, "new")], "\n")
				if resp["error"] != nil || resp["result"] == nil {
					t.Errorf("asked again: got %v, want an edit on line %d", resp, line)
				}
			}
		})
	}
}

func TestRenameOfAParameterIsRefusedWhenANamedArgumentMoved(t *testing.T) {
	t.Parallel()
	const use = "<?php\nstale_go(first: 1);\n"
	r := newStaleRename(t, "<?php\nfunction stale_go($first) {}\n", use)
	r.open(r.in, use)
	r.wantEdit("unchanged", r.rename("$first", "second", func() {}), r.in, 1, 9, "second")
	r.wantStale("changed", r.rename("$first", "second", func() { r.change(r.in, "<?php\n\nstale_go(first: 1);\n") }))
}

func TestRenameIsSentWhenTheFilesItEditsAreAsTheyWere(t *testing.T) {
	t.Parallel()
	r := newStaleRename(t, staleClass, staleClassUse)
	r.wantEdit("closed all along", r.rename("StaleBox", "Crate", func() {}), r.in, 1, 12, "Crate")
	r.wantEdit("opened as it was", r.rename("StaleBox", "Crate", func() { r.open(r.in, staleClassUse) }), r.in, 1, 12, "Crate")
	r.wantEdit("changed and changed back", r.rename("StaleBox", "Crate", func() {
		r.change(r.in, "<?php\n\n")
		r.change(r.in, staleClassUse)
	}), r.in, 1, 12, "Crate")
	r.wantEdit("closed as it was on disk", r.rename("StaleBox", "Crate", func() { r.close(r.in) }), r.in, 1, 12, "Crate")
	other := strings.Replace(r.in, "uses.php", "other.php", 1)
	r.wantEdit("a file it doesn't edit opened", r.rename("StaleBox", "Crate", func() { r.open(other, "<?php\n$a = 1;\n") }), r.in, 1, 12, "Crate")
}

func TestRenameIsRefusedWhenAClosedFileItEditsIsOpenedChanged(t *testing.T) {
	t.Parallel()
	r := newStaleRename(t, staleClass, staleClassUse)
	r.wantStale("opened with other text", r.rename("StaleBox", "Crate", func() { r.open(r.in, "<?php\n\n\nnew StaleBox();\n") }))
	r.change(r.in, "<?php\n\nnew StaleBox();\n")
	r.wantStale("closed without saving", r.rename("StaleBox", "Crate", func() { r.close(r.in) }))
}

// The index can still hold the text an emptied document had, and an empty
// text is how the scan is told a document isn't open.
func TestRenameIsRefusedForAnEmptyDocumentTheIndexHasNotCaughtUpWith(t *testing.T) {
	t.Parallel()
	r := newStaleRename(t, staleClass, staleClassUse)
	r.open(r.in, staleClassUse)
	r.sync()
	r.h.server.docs.Open(r.in, 99, "", true)
	r.wantStale("emptied before", r.rename("StaleBox", "Crate", func() {}))
}
