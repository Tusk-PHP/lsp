package drupal

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

const hookArgStubs = `<?php
namespace Drupal\Core\Extension { interface ModuleHandlerInterface {} class ModuleHandler implements ModuleHandlerInterface {} }
namespace Drupal\Core\Theme { interface ThemeManagerInterface {} }
namespace App { class Other {} }
`

// receiverTypes types the receivers the cases use, by their text.
var receiverTypes = map[string]string{
	"$handler": `Drupal\Core\Extension\ModuleHandler`,
	"$theme":   `\Drupal\Core\Theme\ThemeManagerInterface`,
	"$other":   `App\Other`,
	"$either":  `App\Other Drupal\Core\Extension\ModuleHandler`,
}

func TestHookNameArg(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///stubs.php", hookArgStubs)
	const head = "<?php\nuse Drupal\\Core\\Hook\\Attribute\\Hook;\nuse Other\\Attr;\n"
	for _, c := range []struct {
		code    string
		ok      bool
		name    string
		partial string
		alter   bool
	}{
		{code: "#[Hook('cr|on')] function f() {}", ok: true, name: "cron", partial: "cr"},
		{code: "#[Hook(hook: 'cr|on')] function f() {}", ok: true, name: "cron", partial: "cr"},
		{code: "#[\\Drupal\\Core\\Hook\\Attribute\\Hook('he|lp')] function f() {}", ok: true, name: "help", partial: "he"},
		{code: "#[Hook('cron', method: 'r|un')] class C {}"},
		{code: "#[Hook(['cr|on'])] function f() {}"},
		{code: "#[Attr('cr|on')] function f() {}"},
		{code: "$handler->invokeAll('cr|on');", ok: true, name: "cron", partial: "cr"},
		{code: "$handler->invokeAll(hook: 'cr|on');", ok: true, name: "cron", partial: "cr"},
		{code: "$handler->invokeAllWith('cr|on', $f);", ok: true, name: "cron", partial: "cr"},
		{code: "$handler->hasImplementations('cr|on');", ok: true, name: "cron", partial: "cr"},
		{code: "$handler->invoke('shop', 'he|lp');", ok: true, name: "help", partial: "he"},
		{code: "$handler->invoke('sh|op', 'help');"},
		{code: "$handler->invokeDeprecated('Use X.', 'shop', 'he|lp');", ok: true, name: "help", partial: "he"},
		{code: "$handler->invokeAllDeprecated('Use X.', 'cr|on');", ok: true, name: "cron", partial: "cr"},
		{code: "$handler->invokeAllDeprecated('Use| X.', 'cron');"},
		{code: "$handler->alter('fo|rm', $form);", ok: true, name: "form_alter", partial: "fo", alter: true},
		{code: "$handler->alter(['form', 'form_us|er_form'], $form);", ok: true, name: "form_user_form_alter", partial: "form_us", alter: true},
		{code: "$handler->invokeAll(['cr|on']);"},
		{code: "$handler->alterDeprecated('Use X.', 'fo|rm', $form);", ok: true, name: "form_alter", partial: "fo", alter: true},
		{code: "$theme->alter('fo|rm', $form);", ok: true, name: "form_alter", partial: "fo", alter: true},
		{code: "$theme->alterDeprecated('Use X.', 'fo|rm', $form);"},
		{code: "$theme->invokeAll('cr|on');"},
		{code: "$other->invokeAll('cr|on');"},
		{code: "$either->invokeAll('cr|on');", ok: true, name: "cron", partial: "cr"},
		{code: "$untyped->invokeAll('cr|on');"},
		{code: "$unknown->invokeAll('cr|on');"},
		{code: "$handler->build('cr|on');"},
		{code: "Handler::invokeAll('cr|on');"},
		{code: "invokeAll('cr|on');"},
		{code: "$handler->invokeAll(CR|ON);"},
	} {
		src := head + strings.Replace(c.code, "|", "", 1) + "\n"
		off := uint32(len(head) + strings.Index(c.code, "|"))
		file := parser.ParseFile(src, token.Latest)
		arg, ok := ast.CallArgAt(file.Tree, src, off)
		if !ok {
			if arg, ok = ast.AttributeArgAt(file.Tree, src, off); !ok {
				t.Fatalf("no argument in %q", c.code)
			}
		}
		resolveClass := func(name string) string {
			switch name {
			case "Hook":
				return HookAttributeFQN
			case "Attr":
				return `Other\Attr`
			}
			return name
		}
		receiverClasses := func(e ast.Expr) []string { return strings.Split(receiverTypes[e.Bounds().Text(src)], " ") }
		hook, ok := HookNameArg(idx, arg, resolveClass, receiverClasses)
		if ok != c.ok || hook.Name != c.name || hook.Partial != c.partial || hook.Alter != c.alter {
			t.Errorf("HookNameArg(%q) = %+v, %v", c.code, hook, ok)
		}
	}
}
