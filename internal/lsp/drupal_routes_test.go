package lsp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// A route's name goes to its routing file, and follows it as it is edited,
// saved and deleted; the file's own handlers go to their class.
func TestDrupalRoutesFollowTheirFiles(t *testing.T) {
	t.Parallel()
	const page, pageText = "modules/shop/src/Page.php", "<?php\nnamespace Drupal\\shop;\nclass Page {\n  public function view() { \\Drupal\\Core\\Url::fromRoute('shop.page'); }\n}\n"
	const routing = "modules/shop/shop.routing.yml"
	declaring := func(name string) string {
		return name + ":\n  path: '/shop'\n  defaults:\n    _controller: '\\Drupal\\shop\\Page::view'\n"
	}
	h, root := startWatchedProject(t, map[string]string{
		".tusk-php.json":                 `{"framework": "drupal"}`,
		"core/lib/Drupal/Core/Url.php":   "<?php\nnamespace Drupal\\Core;\nclass Url { public static function fromRoute($route_name) {} }\n",
		"modules/shop/shop.info.yml":     "name: Shop\ntype: module\n",
		"modules/shop/shop.services.yml": "services: {}\n",
		routing:                          declaring("shop.page"),
		page:                             pageText,
	}, watchingClient(), nil)
	uri := h.open(filepath.Join(root, page), pageText)
	path := filepath.Join(root, routing)
	expect := func(when string, found bool) {
		t.Helper()
		var locs []testLocation
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			locs = livewireDefinition(t, h, uri, pageText, "shop.page", 2)
			if found && len(locs) == 1 && strings.HasSuffix(locs[0].URI, "/shop.routing.yml") || !found && len(locs) == 0 {
				return
			}
		}
		t.Fatalf("%s: definition = %+v, want one: %v", when, locs, found)
	}
	expect("once indexed", true)
	write := func(name string) {
		if err := os.WriteFile(path, []byte(declaring(name)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	change := func(kind int) {
		h.notify("workspace/didChangeWatchedFiles", map[string]interface{}{"changes": []map[string]interface{}{{"uri": symbols.PathToURI(path), "type": kind}}})
	}
	yamlURI := h.open(path, declaring("shop.page"))
	if locs := livewireDefinition(t, h, yamlURI, declaring("shop.page"), "::view", 3); len(locs) != 1 || !strings.HasSuffix(locs[0].URI, "/src/Page.php") {
		t.Errorf("_controller: definition = %+v", locs)
	}
	write("shop.renamed")
	h.notify("textDocument/didSave", map[string]interface{}{"textDocument": map[string]interface{}{"uri": yamlURI}})
	expect("after it was renamed and saved", false)
	write("shop.page")
	change(2)
	expect("after it changed back", true)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	change(3)
	expect("after its file was deleted", false)
}
