package lsp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// A render array's '#type' goes to its element's class, and follows the
// file that declares it as it is created, edited and deleted.
func TestDrupalPluginIDsFollowTheirFiles(t *testing.T) {
	t.Parallel()
	const page = "modules/shop/src/Page.php"
	const pageText = "<?php\nnamespace Drupal\\shop;\nfunction page() { return ['#type' => 'price']; }\n"
	const element = "modules/shop/src/Element/Price.php"
	declaring := func(id string) string {
		return "<?php\nnamespace Drupal\\shop\\Element;\nuse Drupal\\Core\\Render\\Attribute\\RenderElement;\n#[RenderElement('" + id + "')]\nclass Price {}\n"
	}
	h, root := startWatchedProject(t, map[string]string{
		".tusk-php.json": `{"framework": "drupal"}`,
		"core/lib/Drupal/Core/Render/Attribute/RenderElement.php": "<?php\nnamespace Drupal\\Core\\Render\\Attribute;\nclass RenderElement {}\n",
		element: declaring("price"),
		page:    pageText,
	}, watchingClient(), nil)
	uri := h.open(filepath.Join(root, page), pageText)
	elementPath := filepath.Join(root, element)
	expect := func(when string, found bool) {
		t.Helper()
		var locs []testLocation
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			locs = livewireDefinition(t, h, uri, pageText, "price", 2)
			if found && len(locs) == 1 && strings.HasSuffix(locs[0].URI, "/Element/Price.php") || !found && len(locs) == 0 {
				return
			}
		}
		t.Fatalf("%s: definition = %+v, want one: %v", when, locs, found)
	}
	expect("once indexed", true)
	change := func(kind int) {
		h.notify("workspace/didChangeWatchedFiles", map[string]interface{}{"changes": []map[string]interface{}{{"uri": symbols.PathToURI(elementPath), "type": kind}}})
	}
	write := func(id string) {
		if err := os.WriteFile(elementPath, []byte(declaring(id)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("amount")
	change(2)
	expect("after its id changed", false)
	write("price")
	change(2)
	expect("after it changed back", true)
	if err := os.Remove(elementPath); err != nil {
		t.Fatal(err)
	}
	change(3)
	expect("after its file was deleted", false)
}
