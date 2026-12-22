package lsp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func startComposerProject(t *testing.T) (*lspHarness, string) {
	t.Helper()
	return startWatchedProject(t, map[string]string{
		"composer.json":                        `{"name": "app/app"}`,
		"vendor/composer/installed.json":       `{"packages": [{"name": "acme/lib", "install-path": "../acme/lib", "autoload": {"psr-4": {"Acme\\": "src/"}}}]}`,
		"vendor/acme/lib/src/Widget.php":       "<?php\nnamespace Acme;\nclass Widget {}\n",
		"vendor/acme/lib/src/Factory.php":      "<?php\nnamespace Acme;\nclass Factory {}\n",
		"vendor/acme/lib/src/Discontinued.php": "<?php\nnamespace Acme;\nclass Discontinued {}\n",
	}, watchingClient(), nil)
}

func waitForLog(t *testing.T, h *lspHarness, prefix string) {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case msg := <-h.notes:
			params, _ := msg["params"].(map[string]interface{})
			if text, _ := params["message"].(string); msg["method"] == "window/logMessage" && strings.HasPrefix(text, prefix) {
				return
			}
		case <-deadline:
			t.Fatalf("timeout waiting for the log message %q", prefix)
		}
	}
}

func TestComposerChangeReindexesVendorFiles(t *testing.T) {
	t.Parallel()
	h, root := startComposerProject(t)
	waitForLog(t, h, "PHP LSP: Indexed 3 vendor files")

	writeProjectFiles(t, root, map[string]string{
		"vendor/acme/lib/src/Factory.php": "<?php\nnamespace Acme;\nclass Factory { public function make(): Widget { return new Widget(); } }\n",
		"vendor/acme/lib/src/Gadget.php":  "<?php\nnamespace Acme;\nclass Gadget extends Widget {}\n",
	})
	if err := os.Remove(filepath.Join(root, "vendor/acme/lib/src/Discontinued.php")); err != nil {
		t.Fatal(err)
	}
	h.notify("workspace/didChangeWatchedFiles", map[string]interface{}{
		"changes": []map[string]interface{}{
			{"uri": symbols.PathToURI(filepath.Join(root, "vendor/acme/lib/src/Other.json")), "type": 2},
			{"uri": symbols.PathToURI(filepath.Join(root, "vendor/composer/installed.json")), "type": 2},
		},
	})
	waitForLog(t, h, "PHP LSP: Re-indexed 3 vendor files after a Composer change")

	widget := symbols.PathToURI(filepath.Join(root, "vendor/acme/lib/src/Widget.php"))
	h.notify("textDocument/didOpen", map[string]interface{}{"textDocument": map[string]interface{}{
		"uri": widget, "languageId": "php", "version": 1, "text": "<?php\nnamespace Acme;\nclass Widget {}\n",
	}})
	var locs []testLocation
	request(t, h, "textDocument/references", widget, map[string]interface{}{"line": 2, "character": 7},
		map[string]interface{}{"context": map[string]interface{}{"includeDeclaration": true}}, &locs)
	byFile := map[string]int{}
	for _, loc := range locs {
		byFile[filepath.Base(loc.URI)]++
	}
	if byFile["Factory.php"] != 2 || byFile["Gadget.php"] != 1 {
		t.Errorf("references find the mentions composer update added to vendor files: %v", byFile)
	}

	var found []struct{ Name string }
	resp := h.readResponse(h.send("workspace/symbol", map[string]interface{}{"query": "Discontinued"}))
	raw, _ := json.Marshal(resp["result"])
	if err := json.Unmarshal(raw, &found); err != nil {
		t.Fatal(err)
	}
	if len(found) != 0 {
		t.Errorf("a class composer update removed is gone from the index: %v", found)
	}
}

func TestComposerChangesInQuickSuccessionReindexOnce(t *testing.T) {
	t.Parallel()
	h, root := startComposerProject(t)
	waitForLog(t, h, "PHP LSP: Indexed 3 vendor files")

	h.notify("workspace/didChangeWatchedFiles", map[string]interface{}{"changes": "not a list"})
	for _, name := range []string{"composer.lock", "vendor/composer/installed.json"} {
		h.notify("workspace/didChangeWatchedFiles", map[string]interface{}{
			"changes": []map[string]interface{}{{"uri": symbols.PathToURI(filepath.Join(root, name)), "type": 2}},
		})
	}
	waitForLog(t, h, "PHP LSP: Re-indexed 3 vendor files after a Composer change")

	deadline := time.After(2 * watchedFilesDelay)
	for {
		select {
		case msg := <-h.notes:
			params, _ := msg["params"].(map[string]interface{})
			if text, _ := params["message"].(string); strings.HasPrefix(text, "PHP LSP: Re-indexed") {
				t.Fatalf("changes inside the delay re-index once, got a second run: %q", text)
			}
		case <-deadline:
			return
		}
	}
}

func TestAVendorFileClosedWithUnsavedEditsIsIndexedFromDiskAgain(t *testing.T) {
	t.Parallel()
	h, root := startComposerProject(t)
	waitForLog(t, h, "PHP LSP: Indexed 3 vendor files")
	index := h.server.mainFolder().index()
	widget := symbols.PathToURI(filepath.Join(root, "vendor/acme/lib/src/Widget.php"))

	openDocument(h, widget, "<?php\nnamespace Acme;\nclass Widget {}\n")
	h.notify("textDocument/didChange", map[string]interface{}{
		"textDocument":   map[string]interface{}{"uri": widget, "version": 2},
		"contentChanges": []map[string]interface{}{{"text": "<?php\nnamespace Acme;\nclass Widget {}\nclass EditedWidget {}\n"}},
	})
	waitFor(t, "the editor's text to be indexed", func() bool { return index.Lookup(`Acme\EditedWidget`) != nil })

	h.notify("textDocument/didClose", map[string]interface{}{"textDocument": map[string]interface{}{"uri": widget}})
	waitFor(t, "the closed vendor file to be indexed from disk", func() bool {
		class := index.Lookup(`Acme\Widget`)
		return class != nil && class.Source == symbols.SourceVendor && index.Lookup(`Acme\EditedWidget`) == nil
	})
	later := "<?php\n// written after indexing\n"
	writeProjectFiles(t, root, map[string]string{"vendor/acme/lib/src/Widget.php": later})
	if got := index.GetFileSource(widget); got != later {
		t.Errorf("the closed vendor file's text is read from disk instead of kept: %q", got)
	}
}

func TestASavedVendorFileClosedInTheEditorIsAVendorFileAgain(t *testing.T) {
	t.Parallel()
	h, root := startComposerProject(t)
	waitForLog(t, h, "PHP LSP: Indexed 3 vendor files")
	index := h.server.mainFolder().index()
	widget := symbols.PathToURI(filepath.Join(root, "vendor/acme/lib/src/Widget.php"))

	openDocument(h, widget, "<?php\nnamespace Acme;\nclass Widget {}\n")
	waitFor(t, "the open file to be indexed as the editor's", func() bool {
		class := index.Lookup(`Acme\Widget`)
		return class != nil && class.Source == symbols.SourceProject
	})
	h.notify("textDocument/didClose", map[string]interface{}{"textDocument": map[string]interface{}{"uri": widget}})
	waitFor(t, "the closed vendor file to be a vendor file again", func() bool {
		class := index.Lookup(`Acme\Widget`)
		return class != nil && class.Source == symbols.SourceVendor
	})
}

func TestVendorFileChangesWaitForComposerToFinish(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h, root := startComposerProject(t)
		waitForLog(t, h, "PHP LSP: Indexed 3 vendor files")
		index := h.server.mainFolder().index()
		changed := func(names ...string) {
			changes := make([]map[string]interface{}, len(names))
			for i, name := range names {
				changes[i] = map[string]interface{}{"uri": symbols.PathToURI(filepath.Join(root, name)), "type": 2}
			}
			h.notify("workspace/didChangeWatchedFiles", map[string]interface{}{"changes": changes})
		}

		// Composer replaces a package's files, then writes installed.json.
		writeProjectFiles(t, root, map[string]string{"vendor/acme/lib/src/Factory.php": "<?php\nnamespace Acme;\nclass Factory { public function make() {} }\n"})
		changed("vendor/acme/lib/src/Factory.php")
		time.Sleep(3 * watchedFilesDelay)
		if index.Lookup(`Acme\Factory::make`) != nil {
			t.Error("a package file Composer replaced waits for the rest of its run")
		}
		changed("vendor/composer/installed.json")
		waitForLog(t, h, "PHP LSP: Re-indexed 3 vendor files after a Composer change")
		if index.Lookup(`Acme\Factory::make`) == nil {
			t.Error("installed.json indexes the replaced file with the packages")
		}

		// A package file edited by hand is indexed again once it is quiet.
		writeProjectFiles(t, root, map[string]string{"vendor/acme/lib/src/Widget.php": "<?php\nnamespace Acme;\nclass Widget { public function spin() {} }\n"})
		changed("vendor/acme/lib/src/Widget.php")
		synctest.Wait() // the server has taken the change
		time.Sleep(vendorFilesDelay)
		synctest.Wait()
		if index.Lookup(`Acme\Widget::spin`) == nil {
			t.Error("a vendor file edited by hand is indexed again")
		}
	})
}
