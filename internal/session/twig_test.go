package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// A service that twig.globals gives every template has the class the
// container knows it by, in completion, hover and definition alike.
func TestTwigGlobalServiceThroughTheSession(t *testing.T) {
	root := t.TempDir()
	for rel, content := range map[string]string{
		"composer.json":             `{"require": {"symfony/framework-bundle": "^7.0"}}`,
		"config/services.yaml":      "services:\n    app.cart:\n        class: App\\Cart\n",
		"config/packages/twig.yaml": "twig:\n    globals:\n        cart: '@app.cart'\n        gone: '@app.gone'\n",
		"src/Cart.php":              "<?php\nnamespace App;\nclass Cart { public function getTotal(): int {} }\n",
		"templates/a.html.twig":     "",
	} {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Open(t.Context(), root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	uri := symbols.PathToURI(filepath.Join(root, "templates", "a.html.twig"))
	at := textpos.Position{Character: len("{{ cart.t")}
	items := s.Completion().GetTwigCompletions(uri, "{{ cart.total }}", at)
	if len(items) != 1 || items[0].Label != "total" {
		t.Errorf("completion: %+v", items)
	}
	if h := s.Hover().GetTwigHover(uri, "{{ cart.total }}", at); h == nil || !strings.Contains(h.Contents.Value, `App\Cart::getTotal`) {
		t.Errorf("hover: %+v", h)
	}
	if locs := s.Analyzer().FindTwigDefinition(uri, "{{ cart.total }}", at); len(locs) != 1 || !strings.HasSuffix(locs[0].URI, "src/Cart.php") {
		t.Errorf("definition: %+v", locs)
	}
	if items := s.Completion().GetTwigCompletions(uri, "{{ gone.total }}", at); items != nil {
		t.Errorf("a service nothing defines has members: %+v", items)
	}
}
