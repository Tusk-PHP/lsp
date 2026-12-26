package lsp

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// A document opened before the project is indexed is published at once,
// without the findings that need the whole index, and again with them once
// indexing has settled. The server indexes only from `initialized` on, so the
// first publish always comes before it.
func TestDiagnosticsArePublishedAgainOnceTheProjectIsIndexed(t *testing.T) {
	t.Parallel()
	const page = `<?php
namespace App;
function page() {
    echo $undefined;
    return [new Known(), new Missing(), missing_function()];
}
`
	root := t.TempDir()
	for name, text := range map[string]string{"composer.json": "{}", "Known.php": "<?php\nnamespace App;\nclass Known {}\n", "page.php": page} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	h := newHarness(t)
	defer h.close()
	h.readResponse(h.send("initialize", map[string]interface{}{"rootUri": symbols.PathToURI(root), "capabilities": map[string]interface{}{}}))
	uri := h.open(filepath.Join(root, "page.php"), page)

	published := func() []string {
		t.Helper()
		var codes []string
		for _, d := range h.awaitDiagnostics(uri, anyDiagnostics) {
			codes = append(codes, d["code"].(string))
		}
		slices.Sort(codes)
		return codes
	}
	if got, want := published(), []string{"undefined-variable"}; !slices.Equal(got, want) {
		t.Errorf("before the project is indexed: got %v, want %v", got, want)
	}

	h.notify("initialized", map[string]interface{}{})
	h.await("settling", h.server.mainFolder().settled)
	if got, want := published(), []string{"undefined-variable", "unknown-class", "unknown-function"}; !slices.Equal(got, want) {
		t.Errorf("once it is: got %v, want %v", got, want)
	}
}
