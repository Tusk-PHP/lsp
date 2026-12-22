package lsp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// fileOpsProject writes files, by path relative to a new project whose
// App\ namespace is app/, and starts a server on it.
func fileOpsProject(t *testing.T, files map[string]string) (*lspHarness, string, map[string]interface{}) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	writeProjectFile(t, root, "composer.json", `{"autoload":{"psr-4":{"App\\":"app/","Root\\":"."}}}`)
	for path, src := range files {
		writeProjectFile(t, root, path, src)
	}
	h := newHarness(t)
	t.Cleanup(h.close)
	resp := h.readResponse(h.send("initialize", map[string]interface{}{
		"rootUri":      symbols.PathToURI(root),
		"capabilities": map[string]interface{}{"workspace": map[string]interface{}{"applyEdit": true}},
	}))
	h.notify("initialized", map[string]interface{}{})
	h.await("indexing", h.server.mainFolder().indexed)
	result := resp["result"].(map[string]interface{})
	return h, root, result["capabilities"].(map[string]interface{})
}

func writeProjectFile(t *testing.T, root, path, src string) {
	t.Helper()
	full := filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
}

func changesOf(t *testing.T, edit interface{}) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	fields, _ := edit.(map[string]interface{})
	changes, _ := fields["changes"].(map[string]interface{})
	for uri, edits := range changes {
		for _, e := range edits.([]interface{}) {
			out[uri] = append(out[uri], e.(map[string]interface{})["newText"].(string))
		}
	}
	return out
}

func TestFileOperationsAreAdvertised(t *testing.T) {
	t.Parallel()
	_, _, caps := fileOpsProject(t, nil)
	ops := caps["workspace"].(map[string]interface{})["fileOperations"].(map[string]interface{})
	for _, op := range []string{"didCreate", "willRename", "didRename"} {
		if ops[op] == nil {
			t.Errorf("%s isn't advertised: %v", op, ops)
		}
	}
	if (&Server{}).fileOperations().DidCreate != nil {
		t.Error("didCreate is advertised to a client that can't apply edits")
	}
}

func TestRenamingAFileUpdatesItsClassAndReindexes(t *testing.T) {
	t.Parallel()
	h, root, _ := fileOpsProject(t, map[string]string{
		"app/Models/Post.php": "<?php\nnamespace App\\Models;\nclass Post {}\n",
		"app/Show.php":        "<?php\nnamespace App;\n/* é */ use App\\Models\\Post;\n",
	})
	oldPath, newPath := filepath.Join(root, "app/Models/Post.php"), filepath.Join(root, "app/Blog/Article.php")
	files := map[string]interface{}{"files": []map[string]string{{"oldUri": symbols.PathToURI(oldPath), "newUri": symbols.PathToURI(newPath)}, {"oldUri": "untitled:x", "newUri": "untitled:y"}}}
	resp := h.readResponse(h.send("workspace/willRenameFiles", files))
	changes := changesOf(t, resp["result"])
	if got := strings.Join(changes[symbols.PathToURI(oldPath)], "|"); got != `App\Blog|Article` {
		t.Errorf("edits in the renamed file = %q", got)
	}
	if got := strings.Join(changes[symbols.PathToURI(filepath.Join(root, "app/Show.php"))], "|"); got != `App\Blog\Article` {
		t.Errorf("edits in its user = %q", got)
	}

	if err := os.Remove(oldPath); err != nil {
		t.Fatal(err)
	}
	writeProjectFile(t, root, "app/Blog/Article.php", "<?php\nnamespace App\\Blog;\nclass Article {}\n")
	h.notify("workspace/didRenameFiles", files)
	deadline := time.Now().Add(serverTimeout)
	for h.server.mainFolder().index().Lookup(`App\Blog\Article`) == nil || h.server.mainFolder().index().Lookup(`App\Models\Post`) != nil {
		if time.Now().After(deadline) {
			t.Fatal("the renamed file was not indexed again")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestWillRenameFilesIsCancelledWhileIndexing(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	defer h.close()
	// No `initialized`: the index is never ready.
	h.readResponse(h.send("initialize", initParams()))
	id := h.send("workspace/willRenameFiles", map[string]interface{}{"files": []map[string]string{{"oldUri": "file:///a.php", "newUri": "file:///b.php"}}})
	h.notify("$/cancelRequest", map[string]interface{}{"id": id})
	if resp := h.readResponse(id); resp["error"] == nil {
		t.Errorf("response = %v, want a cancellation", resp)
	}
}

func TestFileOperationsRejectMalformedParams(t *testing.T) {
	t.Parallel()
	h, _, _ := fileOpsProject(t, nil)
	bad := map[string]interface{}{"files": "none"}
	h.notify("workspace/didRenameFiles", bad)
	h.notify("workspace/didCreateFiles", bad)
	if resp := h.readResponse(h.send("workspace/willRenameFiles", bad)); resp["error"] == nil {
		t.Errorf("response = %v, want an error", resp)
	}
}

// appliedEdits returns the edits the server sends for new files, by path
// relative to root, once the last of them, app/Last.php, got its own.
func appliedEdits(t *testing.T, h *lspHarness, root string, created ...string) map[string]string {
	t.Helper()
	writeProjectFile(t, root, "app/Last.php", "")
	var files []map[string]string
	for _, path := range append(created, "app/Last.php") {
		files = append(files, map[string]string{"uri": symbols.PathToURI(filepath.Join(root, path))})
	}
	files = append([]map[string]string{{"uri": "untitled:Fresh.php"}}, files...)
	h.notify("workspace/didCreateFiles", map[string]interface{}{"files": files})
	out := map[string]string{}
	deadline := time.After(serverTimeout)
	for out["app/Last.php"] == "" {
		select {
		case msg := <-h.responses:
			if msg["method"] != "workspace/applyEdit" {
				continue
			}
			for uri, texts := range changesOf(t, msg["params"].(map[string]interface{})["edit"]) {
				path, _ := symbols.URIToPath(uri)
				rel, _ := filepath.Rel(root, path)
				out[filepath.ToSlash(rel)] = strings.Join(texts, "|")
			}
		case <-deadline:
			t.Fatal("no edit for app/Last.php")
		}
	}
	delete(out, "app/Last.php")
	return out
}

func TestNewClassFilesGetASkeleton(t *testing.T) {
	t.Parallel()
	const strict = "<?php\n\ndeclare(strict_types=1);\n\nnamespace App\\Strict;\n"
	h, root, _ := fileOpsProject(t, map[string]string{
		"app/Strict/A.php":        strict + "class A {}\n",
		"app/Strict/B.php":        strict + "class B {}\n",
		"app/Loose/C.php":         "<?php\nnamespace App\\Loose;\nclass C {}\n",
		"app/Strict/Fresh.php":    "",
		"app/Loose/Sub/Fresh.php": "",
		"app/Full.php":            "<?php\n",
		"app/helpers.php":         "",
		"app/my-dir/Fresh.php":    "",
		"app/Class.php":           "",
		"app/View.blade.php":      "",
		"vendor/x/Fresh.php":      "",
		"config/app.php":          "",
		"app/Open.php":            "",
	})
	h.notify("textDocument/didOpen", map[string]interface{}{"textDocument": map[string]interface{}{
		"uri": symbols.PathToURI(filepath.Join(root, "app/Open.php")), "languageId": "php", "version": 1, "text": "<?php // typed\n",
	}})
	got := appliedEdits(t, h, root, "app/Strict/Fresh.php", "app/Loose/Sub/Fresh.php", "app/Full.php", "app/helpers.php", "app/my-dir/Fresh.php",
		"app/Class.php", "app/View.blade.php", "vendor/x/Fresh.php", "config/app.php", "app/Open.php", "app/Gone.php")
	want := map[string]string{
		"app/Strict/Fresh.php":    "<?php\n\ndeclare(strict_types=1);\n\nnamespace App\\Strict;\n\nclass Fresh\n{\n}\n",
		"app/Loose/Sub/Fresh.php": "<?php\n\nnamespace App\\Loose\\Sub;\n\nclass Fresh\n{\n}\n",
	}
	for path, text := range want {
		if got[path] != text {
			t.Errorf("%s = %q, want %q", path, got[path], text)
		}
	}
	for path, text := range got {
		if _, ok := want[path]; !ok {
			t.Errorf("%s got %q", path, text)
		}
	}
}

func TestCreateObjectFilesGetNoSecondSkeleton(t *testing.T) {
	t.Parallel()
	h, root, _ := fileOpsProject(t, nil)
	h.readResponse(h.send("workspace/executeCommand", map[string]interface{}{
		"command": "tuskPhpLsp.createObject", "arguments": []string{symbols.PathToURI(filepath.Join(root, "app")), "interface", "Shape"},
	}))
	writeProjectFile(t, root, "app/Shape.php", "")
	if got := appliedEdits(t, h, root, "app/Shape.php"); len(got) != 0 {
		t.Errorf("edits = %v, want none: the command's own edit fills the file", got)
	}
}

func TestDeclaresStrictTypes(t *testing.T) {
	for src, want := range map[string]bool{
		"<?php declare(strict_types=1);":            true,
		"<?php /* x */\ndeclare(STRICT_TYPES = 1);": true,
		"<?php declare(strict_types=0);":            false,
		"<?php declare(ticks=1);":                   false,
		"<?php declare(":                            false,
		"<?php class A {}":                          false,
		"":                                          false,
	} {
		if got := declaresStrictTypes(src); got != want {
			t.Errorf("declaresStrictTypes(%q) = %v, want %v", src, got, want)
		}
	}
}
