package lsp

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// A request that scans the project waits for the scan that is running, and
// the message loop goes on meanwhile: others are answered, and it can be
// cancelled.
func TestTheMessageLoopGoesOnWhileAScanWaitsItsTurn(t *testing.T) {
	t.Parallel()
	const source = "<?php\nnamespace App;\nclass Box {}\nnew Box();\n"
	root := t.TempDir()
	for name, text := range map[string]string{"composer.json": `{"autoload": {"psr-4": {"App\\": ""}}}`, "Box.php": source} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	h := newHarness(t)
	defer h.close()
	h.initialize(root)
	f := h.server.mainFolder()
	h.await("settling", f.settled)
	path := filepath.Join(root, "Box.php")
	uri := h.open(path, source)
	at := map[string]any{"line": 2, "character": 7}
	document := map[string]any{"uri": uri}

	release, scanning, scanned := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(scanned)
		first := true
		f.session.Analyzer().FindAllReferences(uri, source, protocol.Position{Line: 2, Character: 7}, func(read string) string {
			if read == uri && first {
				first = false
				close(scanning)
				<-release
			}
			return ""
		})
	}()
	<-scanning
	defer func() { close(release); <-scanned }()

	for method, params := range map[string]map[string]any{
		"textDocument/references":  {"textDocument": document, "position": at, "context": map[string]any{"includeDeclaration": true}},
		"textDocument/rename":      {"textDocument": document, "position": at, "newName": "Crate"},
		"workspace/executeCommand": {"command": protocol.CommandMoveToNamespace, "arguments": []any{uri, `App\Shop`}},
		"workspace/willRenameFiles": {"files": []map[string]any{{
			"oldUri": uri, "newUri": symbols.PathToURI(filepath.Join(root, "Shop", "Box.php")),
		}}},
	} {
		id := h.send(method, params)
		h.expectOnlyProbe()
		h.notify("$/cancelRequest", map[string]any{"id": id})
		if resp := h.nextResponse(); resp["id"] != float64(id) || errorCode(resp) != float64(codeRequestCancelled) {
			t.Errorf("%s: cancelled while it waits, got %v", method, resp)
		}
	}
}
