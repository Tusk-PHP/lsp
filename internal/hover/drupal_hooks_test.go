package hover

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	frameworkdrupal "github.com/Tusk-PHP/lsp/internal/framework/drupal"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

var drupalHookFiles = map[string]string{
	"core/stubs.php": `<?php
namespace Drupal\Core\Hook\Attribute { class Hook { public function __construct(string $hook) {} } }
namespace Drupal\Core\Extension { interface ModuleHandlerInterface {
    public function invokeAll($hook, array $args = []);
} }
`,
	"core/core.api.php": `<?php
/**
 * Perform periodic actions.
 *
 * @param int $interval Seconds since the last run.
 */
function hook_cron($interval) {}
`,
	"modules/shop/shop.info.yml": "name: Shop\ntype: module\ncore_version_requirement: ^11\n",
	"modules/shop/shop.module": `<?php
/**
 * Implements hook_cron().
 */
function shop_cron($interval) {}
function shop_total() {}
`,
	"modules/shop/src/Hook/ShopHooks.php": `<?php
namespace Drupal\shop\Hook;
use Drupal\Core\Hook\Attribute\Hook;
class ShopHooks {
    #[Hook('cron')]
    public function cron(): void {}
}
`,
	"modules/shop/src/Cron.php": `<?php
namespace Drupal\shop;
use Drupal\Core\Extension\ModuleHandlerInterface;
class Cron {
    public function __construct(private ModuleHandlerInterface $moduleHandler) {}
    public function run(): void {
        $this->moduleHandler->invokeAll('cron');
        $this->moduleHandler->invokeAll('unknown');
        shop_cron(1);
        shop_total();
    }
}
`,
}

// drupalHookHover indexes drupalHookFiles under a new root and returns a
// hover provider that knows their hooks.
func drupalHookHover(t *testing.T) (*Provider, *symbols.Index, func(name string) (string, string)) {
	t.Helper()
	root := t.TempDir()
	idx := symbols.NewIndex()
	for name, src := range drupalHookFiles {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(name, ".yml") {
			idx.IndexFile(symbols.PathToURI(path), src)
		}
	}
	p := NewProvider(idx, nil, "drupal")
	p.SetDrupalHooks(frameworkdrupal.DiscoverHooks(idx))
	file := func(name string) (string, string) {
		return symbols.PathToURI(filepath.Join(root, filepath.FromSlash(name))), drupalHookFiles[name]
	}
	return p, idx, file
}

func drupalHoverAt(t *testing.T, p *Provider, uri, src, at string) string {
	t.Helper()
	i := strings.Index(src, at)
	if i < 0 {
		t.Fatalf("%q isn't in the source", at)
	}
	pos := protocol.Position{Line: strings.Count(src[:i], "\n"), Character: i - strings.LastIndex(src[:i], "\n") - 1}
	h := p.GetHover(uri, src, pos)
	if h == nil {
		return ""
	}
	return h.Contents.Value
}

func TestDrupalHookHover(t *testing.T) {
	p, _, file := drupalHookHover(t)
	for _, c := range []struct {
		file, at   string
		implements bool // the card says which hook the symbol implements
		hookCard   bool // the card is hook_cron()'s own
	}{
		{"modules/shop/shop.module", "shop_cron", true, false},
		{"modules/shop/src/Hook/ShopHooks.php", "cron(): void", true, false},
		{"modules/shop/src/Cron.php", "shop_cron(1)", true, false},
		{"modules/shop/src/Hook/ShopHooks.php", "ron')", false, true},
		{"modules/shop/src/Cron.php", "ron');", false, true},
		{"modules/shop/shop.module", "shop_total", false, false},
		{"modules/shop/src/Cron.php", "shop_total()", false, false},
		{"modules/shop/src/Cron.php", "Cron {", false, false},
		{"modules/shop/src/Cron.php", "nknown", false, false},
		{"modules/shop/src/Cron.php", "1);", false, false},
	} {
		uri, src := file(c.file)
		got := drupalHoverAt(t, p, uri, src, c.at)
		implements := strings.Contains(got, "Implements `hook_cron()`")
		hookCard := strings.Contains(got, "**hook_cron**")
		if implements != c.implements || hookCard != c.hookCard {
			t.Errorf("%s at %q: hover = %q", c.file, c.at, got)
			continue
		}
		if (implements || hookCard) && (!strings.Contains(got, "Perform periodic actions.") || !strings.Contains(got, "Seconds since the last run.")) {
			t.Errorf("%s at %q: hover lacks hook_cron()'s documentation: %q", c.file, c.at, got)
		}
	}
}

// While the index has dropped the API file but the hooks haven't been told
// yet, hover names the hook without its documentation.
func TestDrupalHookHoverWithoutTheAPIFile(t *testing.T) {
	p, idx, file := drupalHookHover(t)
	api, _ := file("core/core.api.php")
	idx.RemoveFile(api)
	uri, src := file("modules/shop/shop.module")
	got := drupalHoverAt(t, p, uri, src, "shop_cron")
	if !strings.Contains(got, "Implements `hook_cron()`") || strings.Contains(got, "Perform periodic actions.") {
		t.Errorf("hover = %q", got)
	}
	uri, src = file("modules/shop/src/Cron.php")
	if got := drupalHoverAt(t, p, uri, src, "ron');"); strings.Contains(got, "hook_cron") {
		t.Errorf("hover on the hook's name = %q, want no hook card", got)
	}
}
