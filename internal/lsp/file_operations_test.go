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
		"capabilities": map[string]interface{}{},
	}))
	h.notify("initialized", map[string]interface{}{})
	h.await("indexing", h.server.indexed)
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
	for _, op := range []string{"willRename", "didRename"} {
		if ops[op] == nil {
			t.Errorf("%s isn't advertised: %v", op, ops)
		}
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
	for h.server.index.Lookup(`App\Blog\Article`) == nil || h.server.index.Lookup(`App\Models\Post`) != nil {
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
	id := h.send("workspace/willRenameFiles", map[string]interface{}{"files": []map[string]string{}})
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
	if resp := h.readResponse(h.send("workspace/willRenameFiles", bad)); resp["error"] == nil {
		t.Errorf("response = %v, want an error", resp)
	}
}
