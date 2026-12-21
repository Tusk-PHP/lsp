package completion

import (
	"strings"
	"testing"

	frameworkdrupal "github.com/Tusk-PHP/lsp/internal/framework/drupal"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestDrupalHookNameCompletion(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///site/core/stubs.php", `<?php
namespace Drupal\Core\Hook\Attribute { class Hook { public function __construct(string $hook) {} } }
namespace Drupal\Core\Extension { interface ModuleHandlerInterface {
    public function invokeAll($hook, array $args = []);
    public function alter($type, &$data);
} }
`)
	idx.IndexFile("file:///site/core/core.api.php", `<?php
/** Perform periodic actions. */
function hook_cron() {}
/** Alter forms. */
function hook_form_alter(&$form) {}
function hook_form_FORM_ID_alter(&$form) {}
function hook_help() {}
`)
	src := `<?php
namespace Drupal\shop\Hook;
use Drupal\Core\Hook\Attribute\Hook;
use Drupal\Core\Extension\ModuleHandlerInterface;
class ShopHooks {
    #[Hook('')]
    public function a(): void {}
    #[Hook("fo")]
    public function b(): void {}
    public function c(ModuleHandlerInterface $handler): void {
        $handler->invokeAll('he');
        $handler->alter('');
        strlen('');
    }
}
`
	p := NewProvider(idx, nil, "drupal")
	complete := func(anchor string) []protocol.CompletionItem {
		i := strings.Index(src, anchor) + len(anchor)
		pos := protocol.Position{Line: strings.Count(src[:i], "\n"), Character: i - strings.LastIndex(src[:i], "\n") - 1}
		return p.GetCompletions("file:///site/modules/shop/src/Hook/ShopHooks.php", src, pos)
	}
	labels := func(items []protocol.CompletionItem) string {
		var out []string
		for _, it := range items {
			out = append(out, it.Label)
		}
		return strings.Join(out, " ")
	}
	if got := labels(complete("#[Hook('")); strings.Contains(got, "cron") {
		t.Errorf("without Drupal hooks, #[Hook(' offered %q", got)
	}

	p.SetDrupalHooks(frameworkdrupal.DiscoverHooks(idx))
	items := complete("#[Hook('")
	if got := labels(items); got != "cron form_FORM_ID_alter form_alter help" {
		t.Errorf("#[Hook(' offered %q", got)
	}
	for _, it := range items {
		if it.Label == "cron" && (it.Detail != "hook_cron()" || it.Documentation != "Perform periodic actions.") {
			t.Errorf("cron item = %+v", it)
		}
		if it.Label == "help" && it.Documentation != "" {
			t.Errorf("help item has documentation %q", it.Documentation)
		}
	}
	if got := labels(complete(`#[Hook("fo`)); got != "form_FORM_ID_alter form_alter" {
		t.Errorf(`#[Hook("fo offered %q`, got)
	}
	if got := labels(complete("invokeAll('he")); got != "help" {
		t.Errorf("invokeAll('he offered %q", got)
	}
	if got := labels(complete("alter('")); got != "form form_FORM_ID" {
		t.Errorf("alter(' offered %q", got)
	}
	if got := labels(complete("public function c(Module")); strings.Contains(got, "cron") {
		t.Errorf("outside an argument, hooks were offered: %q", got)
	}
	if got := labels(complete("strlen('")); strings.Contains(got, "cron") {
		t.Errorf("strlen(' offered hooks: %q", got)
	}
}
