//go:build unix

package lsp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// startFormattingProject starts the server on a project whose vendor/bin/pint
// formats the file it is given in place: two spaces become one.
func startFormattingProject(t *testing.T, files map[string]string, options map[string]interface{}) (*lspHarness, string, map[string]interface{}) {
	t.Helper()
	root := t.TempDir()
	files["vendor/bin/pint"] = "#!/bin/sh\nfor last; do :; done\nsed 's/  / /g' \"$last\" > \"$last.tmp\" && mv \"$last.tmp\" \"$last\"\n"
	writeProjectFiles(t, root, files)
	if err := os.Chmod(filepath.Join(root, "vendor/bin/pint"), 0o755); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t)
	t.Cleanup(h.close)
	params := map[string]interface{}{"rootUri": symbols.PathToURI(root), "processId": nil, "capabilities": map[string]interface{}{}}
	if options != nil {
		params["initializationOptions"] = options
	}
	caps := h.readResponse(h.send("initialize", params))["result"].(map[string]interface{})["capabilities"].(map[string]interface{})
	h.notify("initialized", map[string]interface{}{})
	return h, root, caps
}

func TestFormatDocumentAnswersWithPintsEditsToTheOpenText(t *testing.T) {
	t.Parallel()
	onDisk := "<?php\necho 'é';\n"
	h, root, caps := startFormattingProject(t, map[string]string{"app/Order.php": onDisk}, nil)
	if caps["documentFormattingProvider"] != true {
		t.Fatalf("a project with Pint advertises formatting, got %v", caps["documentFormattingProvider"])
	}
	path := filepath.Join(root, "app/Order.php")
	uri := symbols.PathToURI(path)
	// The buffer differs from the file on disk, and its last line, which
	// has no line break, holds a character UTF-16 counts differently: 13
	// bytes, 12 UTF-16 units.
	h.notify("textDocument/didOpen", map[string]interface{}{"textDocument": map[string]interface{}{"uri": uri, "languageId": "php", "version": 1, "text": "<?php\n\necho  'é';  "}})
	resp := h.readResponse(h.send("textDocument/formatting", map[string]interface{}{"textDocument": map[string]interface{}{"uri": uri}, "options": map[string]interface{}{"tabSize": 4, "insertSpaces": true}}))
	var edits []protocol.TextEdit
	raw, _ := json.Marshal(resp["result"])
	if err := json.Unmarshal(raw, &edits); err != nil {
		t.Fatal(err)
	}
	want := protocol.TextEdit{Range: protocol.Range{Start: protocol.Position{Line: 2}, End: protocol.Position{Line: 2, Character: 12}}, NewText: "echo 'é'; "}
	if len(edits) != 1 || edits[0] != want {
		t.Errorf("got %+v, want only the changed line replaced, in UTF-16 columns: %+v", edits, want)
	}
	if got, _ := os.ReadFile(path); string(got) != onDisk {
		t.Errorf("the file on disk is not touched, got %q", got)
	}
}

func TestFormatDocumentIsNotOfferedWithPintTurnedOff(t *testing.T) {
	t.Parallel()
	h, root, caps := startFormattingProject(t, map[string]string{"app/Order.php": "<?php\necho  1;\n"}, map[string]interface{}{"pintEnabled": false})
	if _, advertised := caps["documentFormattingProvider"]; advertised {
		t.Errorf("formatting is advertised only when Pint can run, got %v", caps["documentFormattingProvider"])
	}
	uri := symbols.PathToURI(filepath.Join(root, "app/Order.php"))
	h.notify("textDocument/didOpen", map[string]interface{}{"textDocument": map[string]interface{}{"uri": uri, "languageId": "php", "version": 1, "text": "<?php\necho  1;\n"}})
	resp := h.readResponse(h.send("textDocument/formatting", map[string]interface{}{"textDocument": map[string]interface{}{"uri": uri}}))
	if edits, ok := resp["result"].([]interface{}); !ok || len(edits) != 0 {
		t.Errorf("without Pint a formatting request gets no edits, got %+v", resp)
	}
}

func TestFormatDocumentLeavesBladeViewsAlone(t *testing.T) {
	t.Parallel()
	h, root, _ := startFormattingProject(t, map[string]string{"artisan": "", "resources/views/home.blade.php": "<p>{{  $a }}</p>\n"}, nil)
	uri := symbols.PathToURI(filepath.Join(root, "resources/views/home.blade.php"))
	h.notify("textDocument/didOpen", map[string]interface{}{"textDocument": map[string]interface{}{"uri": uri, "languageId": "blade", "version": 1, "text": "<p>{{  $a }}</p>\n"}})
	resp := h.readResponse(h.send("textDocument/formatting", map[string]interface{}{"textDocument": map[string]interface{}{"uri": uri}}))
	if edits, ok := resp["result"].([]interface{}); !ok || len(edits) != 0 {
		t.Errorf("Pint would reformat a template's markup, so it gets no edits, got %+v", resp)
	}
}
