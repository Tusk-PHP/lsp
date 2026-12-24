//go:build unix

package lsp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

// formattingRegistrations lists the formatting registrations and
// unregistrations the server sent, in order, until it has been quiet for
// quiet.
func (h *lspHarness) formattingRegistrations(quiet time.Duration) []string {
	h.t.Helper()
	var got []string
	for {
		select {
		case msg := <-h.responses:
			params, _ := msg["params"].(map[string]interface{})
			for _, key := range []string{"registrations", "unregisterations"} {
				list, _ := params[key].([]interface{})
				for _, r := range list {
					if r.(map[string]interface{})["method"] == "textDocument/formatting" {
						got = append(got, msg["method"].(string))
					}
				}
			}
		case <-time.After(quiet):
			return got
		}
	}
}

func TestFormattingIsRegisteredOnceComposerInstallsPint(t *testing.T) {
	// No pint on the PATH: only the project's vendor/bin counts.
	t.Setenv("PATH", "/usr/bin:/bin")
	root := t.TempDir()
	writeProjectFiles(t, root, map[string]string{"composer.json": `{}`, "app/Order.php": "<?php\necho  1;\n"})
	h := newHarness(t)
	t.Cleanup(h.close)
	caps := h.readResponse(h.send("initialize", map[string]interface{}{"rootUri": symbols.PathToURI(root), "processId": nil, "capabilities": map[string]interface{}{
		"textDocument": map[string]interface{}{"formatting": map[string]interface{}{"dynamicRegistration": true}},
		"workspace":    map[string]interface{}{"didChangeWatchedFiles": map[string]interface{}{"dynamicRegistration": true}},
	}}))["result"].(map[string]interface{})["capabilities"].(map[string]interface{})
	if _, advertised := caps["documentFormattingProvider"]; advertised {
		t.Errorf("a client that registers formatting dynamically doesn't get it from initialize, got %v", caps["documentFormattingProvider"])
	}
	h.notify("initialized", map[string]interface{}{})
	<-h.server.mainFolder().indexed
	if got := h.formattingRegistrations(300 * time.Millisecond); len(got) != 0 {
		t.Errorf("without Pint formatting isn't registered, got %v", got)
	}

	installed := filepath.Join(root, "vendor/composer/installed.json")
	composerRan := func() {
		h.notify("workspace/didChangeWatchedFiles", map[string]interface{}{"changes": []map[string]interface{}{{"uri": symbols.PathToURI(installed), "type": 2}}})
	}
	pint := filepath.Join(root, "vendor/bin/pint")
	writeProjectFiles(t, root, map[string]string{"vendor/composer/installed.json": `{"packages": []}`, "vendor/bin/pint": "#!/bin/sh\nfor last; do :; done\nsed 's/  / /g' \"$last\" > \"$last.tmp\" && mv \"$last.tmp\" \"$last\"\n"})
	if err := os.Chmod(pint, 0o755); err != nil {
		t.Fatal(err)
	}
	composerRan()
	req := h.readServerRequest("client/registerCapability")
	reg := req["params"].(map[string]interface{})["registrations"].([]interface{})[0].(map[string]interface{})
	if reg["method"] != "textDocument/formatting" || reg["id"] != formattingRegistrationID {
		t.Fatalf("installing Pint registers formatting, got %v", req)
	}
	if opts, ok := reg["registerOptions"].(map[string]interface{}); !ok || opts["documentSelector"] != nil {
		t.Errorf("the registration leaves the documents to the client's selector, got %v", reg["registerOptions"])
	}
	uri := symbols.PathToURI(filepath.Join(root, "app/Order.php"))
	h.notify("textDocument/didOpen", map[string]interface{}{"textDocument": map[string]interface{}{"uri": uri, "languageId": "php", "version": 1, "text": "<?php\necho  1;\n"}})
	resp := h.readResponse(h.send("textDocument/formatting", map[string]interface{}{"textDocument": map[string]interface{}{"uri": uri}}))
	if edits, _ := resp["result"].([]interface{}); len(edits) != 1 {
		t.Errorf("a Pint installed after startup formats, got %+v", resp)
	}

	composerRan()
	if got := h.formattingRegistrations(500 * time.Millisecond); len(got) != 0 {
		t.Errorf("a Composer run that keeps Pint registers nothing again, got %v", got)
	}
	if err := os.Remove(pint); err != nil {
		t.Fatal(err)
	}
	composerRan()
	h.readServerRequest("client/unregisterCapability")
}

func TestTurningPintOffAndOnUnregistersAndRegistersFormatting(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeProjectFiles(t, root, map[string]string{"app/Order.php": "<?php\n", "vendor/bin/pint": "#!/bin/sh\nexit 0\n"})
	if err := os.Chmod(filepath.Join(root, "vendor/bin/pint"), 0o755); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t)
	t.Cleanup(h.close)
	h.readResponse(h.send("initialize", map[string]interface{}{"rootUri": symbols.PathToURI(root), "processId": nil, "capabilities": map[string]interface{}{
		"textDocument": map[string]interface{}{"formatting": map[string]interface{}{"dynamicRegistration": true}},
	}}))
	h.notify("initialized", map[string]interface{}{})
	h.readServerRequest("client/registerCapability")
	h.notify("workspace/didChangeConfiguration", map[string]interface{}{"settings": map[string]interface{}{"pintEnabled": false}})
	h.readServerRequest("client/unregisterCapability")
	h.notify("workspace/didChangeConfiguration", map[string]interface{}{"settings": map[string]interface{}{"pintEnabled": true}})
	h.readServerRequest("client/registerCapability")
}

func TestFormatDocumentOfFormattedTextIsNoEdits(t *testing.T) {
	t.Parallel()
	h, root, _ := startFormattingProject(t, map[string]string{"app/Order.php": "<?php\necho 1;\n"}, nil)
	uri := symbols.PathToURI(filepath.Join(root, "app/Order.php"))
	h.notify("textDocument/didOpen", map[string]interface{}{"textDocument": map[string]interface{}{"uri": uri, "languageId": "php", "version": 1, "text": "<?php\necho 1;\n"}})
	resp := h.readResponse(h.send("textDocument/formatting", map[string]interface{}{"textDocument": map[string]interface{}{"uri": uri}}))
	if edits, ok := resp["result"].([]interface{}); !ok || len(edits) != 0 {
		t.Errorf("text Pint leaves alone gets an empty list of edits, got %+v", resp)
	}
}

func TestFormatDocumentWithMalformedParamsIsRejected(t *testing.T) {
	t.Parallel()
	h, _, _ := startFormattingProject(t, map[string]string{}, nil)
	assertInvalidParams(t, h.readResponse(h.send("textDocument/formatting", "not an object")), "textDocument/formatting")
}

func TestFormattingIsRegisteredWhileAnyFolderHasPint(t *testing.T) {
	t.Setenv("PATH", "/usr/bin:/bin")
	h, dir := startFolders(t, map[string]string{"shop/a.php": "<?php\n", "blog/a.php": "<?php\n", "blog/vendor/bin/pint": "#!/bin/sh\n"}, map[string]interface{}{
		"textDocument": map[string]interface{}{"formatting": map[string]interface{}{"dynamicRegistration": true}},
	}, "shop")
	if err := os.Chmod(filepath.Join(dir, "blog/vendor/bin/pint"), 0o755); err != nil {
		t.Fatal(err)
	}
	h.changeFolders(workspaceFolders(filepath.Join(dir, "blog")), nil)
	h.readServerRequest("client/registerCapability")
	h.changeFolders(nil, workspaceFolders(filepath.Join(dir, "blog")))
	h.readServerRequest("client/unregisterCapability")
}

func TestFormatDocumentKeepsTheFilesLineEnding(t *testing.T) {
	t.Parallel()
	for _, ending := range []string{"\n", "\r\n", "\r"} {
		h, root, _ := startFormattingProject(t, map[string]string{}, nil)
		// Like Pint's presets, it writes \n whatever the file had.
		writeProjectFiles(t, root, map[string]string{"vendor/bin/pint": "#!/bin/sh\nfor last; do :; done\ntr -d '\\r' < \"$last\" | sed 's/{ /{\\\n/' > \"$last.tmp\" && mv \"$last.tmp\" \"$last\"\n"})
		uri := symbols.PathToURI(filepath.Join(root, "app/Order.php"))
		text := strings.ReplaceAll("<?php\n\nif (1) { echo 'é'; }\necho 2;\n", "\n", ending)
		openDocument(h, uri, text)
		edits := resultAs[[]protocol.TextEdit](t, h, "textDocument/formatting", map[string]interface{}{"textDocument": map[string]interface{}{"uri": uri}, "options": map[string]interface{}{}})
		if len(edits) != 1 || edits[0].Range.Start.Line != 2 || edits[0].Range.End.Line != 3 {
			t.Errorf("%q: got %+v, want one edit to the only changed line", ending, edits)
		}
		if got, want := applyTextEdits(t, text, edits), strings.ReplaceAll("<?php\n\nif (1) {\necho 'é'; }\necho 2;\n", "\n", ending); got != want {
			t.Errorf("%q: formatting gives %q, want %q", ending, got, want)
		}
	}
}
