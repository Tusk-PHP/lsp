package analyzer

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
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
    public function alter($type, &$data);
} }
`,
	"core/core.api.php": `<?php
/** Perform periodic actions. */
function hook_cron() {}
/** Alter forms. */
function hook_form_alter(&$form) {}
`,
	"modules/shop/shop.info.yml": "name: Shop\ntype: module\ncore_version_requirement: ^11\n",
	"modules/shop/shop.module": `<?php
function shop_cron() {}
function shop_form_alter(&$form) {}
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
function helper() {}
class Cron {
    public function __construct(private ModuleHandlerInterface $moduleHandler) {}
    public function run(): void {
        $this->moduleHandler->invokeAll('cron');
        $this->moduleHandler->alter('form', $form);
        $this->moduleHandler->invokeAll('unknown');
        strlen('cron');
    }
}
`,
}

// drupalHookAnalyzer indexes drupalHookFiles under a new root and returns
// an analyzer that knows their hooks.
func drupalHookAnalyzer(t *testing.T) (*Analyzer, func(name string) (string, string)) {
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
	a := NewAnalyzer(idx, nil)
	a.SetDrupalHooks(frameworkdrupal.DiscoverHooks(idx))
	file := func(name string) (string, string) {
		return symbols.PathToURI(filepath.Join(root, filepath.FromSlash(name))), drupalHookFiles[name]
	}
	return a, file
}

func locationLines(locs []protocol.Location) []string {
	var out []string
	for _, loc := range locs {
		out = append(out, filepath.Base(loc.URI)+":"+strconv.Itoa(loc.Range.Start.Line))
	}
	slices.Sort(out)
	return out
}

func TestDrupalHookDefinition(t *testing.T) {
	a, file := drupalHookAnalyzer(t)
	api, _ := file("core/core.api.php")
	for _, c := range []struct {
		file, at string
		line     int // in core.api.php; -1 for the symbol itself, -2 for none, -3 for not a hook
	}{
		{"modules/shop/src/Hook/ShopHooks.php", "ron')", 2},
		{"modules/shop/src/Hook/ShopHooks.php", "cron(): void", 2},
		{"modules/shop/shop.module", "shop_cron", 2},
		{"modules/shop/shop.module", "shop_form_alter", 4},
		{"modules/shop/shop.module", "shop_total", -1},
		{"modules/shop/src/Cron.php", "ron');\n        $this->moduleHandler->alter", 2},
		{"modules/shop/src/Cron.php", "orm', $form", 4},
		{"modules/shop/src/Cron.php", "nknown", -2},
		{"modules/shop/src/Cron.php", "ron');\n    }", -3},
		{"modules/shop/src/Cron.php", "helper", -1},
		{"modules/shop/src/Cron.php", "ModuleHandlerInterface;", -3},
	} {
		uri, src := file(c.file)
		loc := a.FindDefinition(uri, src, positionOf(t, src, c.at))
		switch {
		case c.line == -1:
			if loc == nil || loc.URI != uri {
				t.Errorf("%s at %q: definition = %v, want the symbol itself", c.file, c.at, loc)
			}
		case c.line == -2:
			if loc != nil {
				t.Errorf("%s at %q: definition = %v, want none", c.file, c.at, loc)
			}
		case c.line == -3:
			if loc != nil && loc.URI == api {
				t.Errorf("%s at %q: definition = %v, want no hook", c.file, c.at, loc)
			}
		case loc == nil || loc.URI != api || loc.Range.Start.Line != c.line:
			t.Errorf("%s at %q: definition = %v, want core.api.php line %d", c.file, c.at, loc, c.line)
		}
	}
}

func TestDrupalHookImplementationsAndReferences(t *testing.T) {
	a, file := drupalHookAnalyzer(t)
	uri, src := file("core/core.api.php")
	pos := positionOf(t, src, "hook_cron")
	want := []string{"ShopHooks.php:5", "shop.module:1"}
	if got := locationLines(a.FindImplementation(uri, src, pos)); !slices.Equal(got, want) {
		t.Errorf("implementations of hook_cron() = %v, want %v", got, want)
	}
	refs := locationLines(a.FindReferences(uri, src, pos))
	for _, w := range want {
		if !slices.Contains(refs, w) {
			t.Errorf("references of hook_cron() = %v, want %s among them", refs, w)
		}
	}

	uri, src = file("modules/shop/src/Cron.php")
	if got := locationLines(a.FindImplementation(uri, src, positionOf(t, src, "orm', $form"))); !slices.Equal(got, []string{"shop.module:2"}) {
		t.Errorf("implementations of alter('form') = %v", got)
	}
	if got := a.FindImplementation(uri, src, positionOf(t, src, "nknown")); got != nil {
		t.Errorf("implementations of an undocumented hook = %v", got)
	}

	if got := a.FindImplementation(uri, src, protocol.Position{Line: 100}); got != nil {
		t.Errorf("implementations past the end of the file = %v", got)
	}

	// On an implementation's own name, go to implementation isn't about the
	// hook.
	uri, src = file("modules/shop/shop.module")
	if got := a.FindImplementation(uri, src, positionOf(t, src, "shop_cron")); got != nil {
		t.Errorf("implementations of shop_cron() = %v", got)
	}
}

// Without Drupal hooks, as in any other project, hook_cron() is a plain
// function.
func TestDrupalHooksUnsetLeaveFunctionsAlone(t *testing.T) {
	a, file := drupalHookAnalyzer(t)
	a.SetDrupalHooks(nil)
	uri, src := file("core/core.api.php")
	if got := a.FindImplementation(uri, src, positionOf(t, src, "hook_cron")); got != nil {
		t.Errorf("implementations = %v, want none", got)
	}
	uri, src = file("modules/shop/shop.module")
	if loc := a.FindDefinition(uri, src, positionOf(t, src, "shop_cron")); loc == nil || loc.URI != uri {
		t.Errorf("definition of shop_cron = %v, want itself", loc)
	}
}
