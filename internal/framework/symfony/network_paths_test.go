package symfony

import (
	"path/filepath"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// Elsewhere than on Windows `//tmp/x` is /tmp/x, so the file is there to be
// read if it is looked for.
func TestARouteImportCantNameAnotherMachine(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "composer.json"), "{}\n")
	shared := filepath.Join(root, "shared.yaml")
	mustWriteFile(t, shared, "home:\n  path: /\n")
	for resource, want := range map[string]int{shared: 1, "/" + filepath.ToSlash(shared): 0} {
		mustWriteFile(t, filepath.Join(root, "config", "routes.yaml"), "x:\n  resource: '"+resource+"'\n")
		loader := newRouteLoader(symbols.NewIndex(), func(string) (string, bool) { return "", false }, NewBundleCatalog())
		if got := loader.appRoutes(root); len(got) != want {
			t.Errorf("%s: %d routes, want %d", resource, len(got), want)
		}
	}
}
