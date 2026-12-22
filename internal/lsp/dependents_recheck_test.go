package lsp

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func hasCode(code string) func([]map[string]interface{}) bool {
	return func(diags []map[string]interface{}) bool {
		for _, d := range diags {
			if d["code"] == code {
				return true
			}
		}
		return false
	}
}

func lacksCode(code string) func([]map[string]interface{}) bool {
	has := hasCode(code)
	return func(diags []map[string]interface{}) bool { return !has(diags) }
}

// dependentsHarness is a server over a project of A.php and B.php, both open.
type dependentsHarness struct {
	*lspHarness
	aURI, bURI string
	version    int
}

func newDependentsHarness(t *testing.T, aSrc, bSrc string) *dependentsHarness {
	t.Helper()
	root := t.TempDir()
	h := &dependentsHarness{lspHarness: newHarness(t), version: 1}
	t.Cleanup(h.close)
	files := map[string]*string{"A.php": &h.aURI, "B.php": &h.bURI}
	sources := map[string]string{"A.php": aSrc, "B.php": bSrc}
	for name, uri := range files {
		path := filepath.Join(root, name)
		if err := os.WriteFile(path, []byte(sources[name]), 0o644); err != nil {
			t.Fatal(err)
		}
		*uri = symbols.PathToURI(path)
	}
	h.initialize(root)
	// Wait for the re-publish that follows indexing too, so it can't be
	// taken for a re-check the test caused.
	h.await("indexing", h.server.mainFolder().settled)
	for name, uri := range files {
		h.notify("textDocument/didOpen", map[string]interface{}{
			"textDocument": map[string]interface{}{"uri": *uri, "languageId": "php", "version": 1, "text": sources[name]},
		})
	}
	return h
}

func (h *dependentsHarness) change(uri, text string) {
	h.version++
	h.notify("textDocument/didChange", map[string]interface{}{
		"textDocument":   map[string]interface{}{"uri": uri, "version": h.version},
		"contentChanges": []map[string]interface{}{{"text": text}},
	})
}

func (h *dependentsHarness) save(uri, text string) {
	h.notify("textDocument/didSave", map[string]interface{}{"textDocument": map[string]interface{}{"uri": uri}, "text": text})
}

// An edit to A.php that changes what it declares re-checks the open B.php,
// whether it comes as typing or as a save with the new text: the error B
// shows goes away when A is fixed, and comes back when A is changed back.
func TestEditingASignatureRechecksOtherOpenFiles(t *testing.T) {
	t.Parallel()
	const broken = "<?php\nfunction make(int $id, int $other) {}\n"
	const fixed = "<?php\nfunction make(int $id) {}\n"
	for name, edit := range map[string]func(h *dependentsHarness, text string){
		"didChange": func(h *dependentsHarness, text string) { h.change(h.aURI, text) },
		"didSave":   func(h *dependentsHarness, text string) { h.save(h.aURI, text) },
	} {
		t.Run(name, func(t *testing.T) {
			h := newDependentsHarness(t, broken, "<?php\nmake(1);\n")
			h.awaitDiagnostics(h.bURI, hasCode("argument-count-mismatch"))
			edit(h, fixed)
			h.awaitDiagnostics(h.bURI, lacksCode("argument-count-mismatch"))
			edit(h, broken)
			h.awaitDiagnostics(h.bURI, hasCode("argument-count-mismatch"))
		})
	}
}

// A return type, a parent class and a method that B.php reads through are
// part of A.php's surface too.
func TestEditingATypeOrParentRechecksOtherOpenFiles(t *testing.T) {
	t.Parallel()
	const a = `<?php
class Base { public function hello(): void {} }
class Other {}
class Child extends Base {}
function child(): Child { return new Child(); }
class Door { public function open(): void {} }
`
	const b = "<?php\nchild()->hello();\n(new Door())->open();\n"
	for name, edit := range map[string][2]string{
		"a parent":      {"class Child extends Base", "class Child extends Other"},
		"a return type": {"function child(): Child", "function child(): Other"},
		"a method":      {"function open", "function close"},
	} {
		t.Run(name, func(t *testing.T) {
			h := newDependentsHarness(t, a, b)
			h.awaitDiagnostics(h.bURI, func(diags []map[string]interface{}) bool { return len(diags) == 0 })
			h.change(h.aURI, strings.Replace(a, edit[0], edit[1], 1))
			h.awaitDiagnostics(h.bURI, func(diags []map[string]interface{}) bool { return len(diags) > 0 })
			h.change(h.aURI, a)
			h.awaitDiagnostics(h.bURI, func(diags []map[string]interface{}) bool { return len(diags) == 0 })
		})
	}
}

// An edit inside a function body, or one to a comment, leaves what A.php
// declares as it was, so B.php isn't checked again.
func TestABodyOnlyEditDoesNotRecheckOtherOpenFiles(t *testing.T) {
	t.Parallel()
	const a = "<?php\nfunction make(int $id) {\n    return $id;\n}\n"
	h := newDependentsHarness(t, a, "<?php\nmake(1);\n")
	h.awaitDiagnostics(h.bURI, anyDiagnostics)
	h.change(h.aURI, strings.Replace(a, "return $id;", "// twice\n    return $id * 2;", 1))
	// Wait for a publish of A after the edit (it may be the one from
	// opening it, so wait on), as a re-check of B would be scheduled with it.
	h.awaitDiagnostics(h.aURI, anyDiagnostics)
	time.Sleep(3 * defaultDiagnosticsDelay)
	for {
		select {
		case msg := <-h.notes:
			params, _ := msg["params"].(map[string]interface{})
			if msg["method"] == "textDocument/publishDiagnostics" && params["uri"] == h.bURI {
				t.Fatal("a body-only edit to A.php re-checked B.php")
			}
			continue
		default:
		}
		break
	}
}

// Adding a relation to a model in the editor re-checks another open, saved
// file that eager-loads it: the on-save unknown-relation finding goes away.
func TestEditingAModelRechecksAFileUsingItsRelations(t *testing.T) {
	t.Parallel()
	requireLaravelVendor(t)
	root, err := filepath.Abs("../../testdata/laravel")
	if err != nil {
		t.Fatal(err)
	}
	modelPath := filepath.Join(root, "app/Models/Product.php")
	data, err := os.ReadFile(modelPath)
	if err != nil {
		t.Skip("testdata/laravel isn't available")
	}
	modelSrc, modelURI := string(data), symbols.PathToURI(modelPath)
	h := newHarness(t)
	defer h.close()
	h.initialize(root)
	h.await("indexing", h.server.mainFolder().indexed)
	h.await("model analysis", h.server.mainFolder().modelsAnalyzed)

	open := func(uri, text string) {
		h.notify("textDocument/didOpen", map[string]interface{}{
			"textDocument": map[string]interface{}{"uri": uri, "languageId": "php", "version": 1, "text": text},
		})
	}
	open(modelURI, modelSrc)
	useURI := symbols.PathToURI(filepath.Join(root, "app/Http/Controllers/SupplierProbeController.php"))
	open(useURI, `<?php
namespace App\Http\Controllers;

use App\Models\Product;

class SupplierProbeController
{
    public function index()
    {
        Product::with('supplier')->get();
    }
}
`)
	h.notify("textDocument/didSave", map[string]interface{}{"textDocument": map[string]interface{}{"uri": useURI}})
	h.awaitDiagnostics(useURI, hasCode("unknown-relation"))

	edited := strings.Replace(modelSrc, "    public function category(): BelongsTo", `    public function supplier(): BelongsTo
    {
        return $this->belongsTo(Category::class);
    }

    public function category(): BelongsTo`, 1)
	if edited == modelSrc {
		t.Fatal("Product.php no longer has the category() relation this test edits next to")
	}
	h.notify("textDocument/didChange", map[string]interface{}{
		"textDocument":   map[string]interface{}{"uri": modelURI, "version": 2},
		"contentChanges": []map[string]interface{}{{"text": edited}},
	})
	h.awaitDiagnostics(useURI, lacksCode("unknown-relation"))
}

// With diagnostics turned off, an edit schedules no re-check, and before the
// workspace is indexed neither does one: indexing publishes them all.
func TestNoRecheckIsScheduledWithoutDiagnosticsOrBeforeIndexing(t *testing.T) {
	t.Parallel()
	s := newServerWithWorkspace(t, io.Discard)
	pending := func() bool {
		s.mainFolder().dependents.mu.Lock()
		defer s.mainFolder().dependents.mu.Unlock()
		return s.mainFolder().dependents.timer != nil
	}
	s.scheduleDependentsRecheck(s.mainFolder(), "file:///A.php")
	if pending() {
		t.Error("a re-check was scheduled before the workspace was indexed")
	}
	close(s.mainFolder().indexed)
	cfg := *s.mainFolder().config()
	cfg.DiagnosticsEnabled = false
	s.mainFolder().cfg.Store(&cfg)
	s.scheduleDependentsRecheck(s.mainFolder(), "file:///A.php")
	if pending() {
		t.Error("a re-check was scheduled with diagnostics turned off")
	}
}
