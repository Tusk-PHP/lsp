package drupal

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

const (
	moduleHandlerFQN = `Drupal\Core\Extension\ModuleHandlerInterface`
	themeManagerFQN  = `Drupal\Core\Theme\ThemeManagerInterface`
)

// hookArgument says which argument of a hook-invoking method names the hook:
// its position and its parameter's name. alter is set when it names an
// alter type, the hook being <type>_alter, and may be an array of types.
type hookArgument struct {
	position int
	name     string
	alter    bool
}

// moduleHandlerHookArgs are ModuleHandlerInterface's methods that take a
// hook's name, by lowercase method name.
var moduleHandlerHookArgs = map[string]hookArgument{
	"invokeall":           {0, "hook", false},
	"invokeallwith":       {0, "hook", false},
	"invoke":              {1, "hook", false},
	"hasimplementations":  {0, "hook", false},
	"invokedeprecated":    {2, "hook", false},
	"invokealldeprecated": {1, "hook", false},
	"alter":               {0, "type", true},
	"alterdeprecated":     {1, "type", true},
}

// HookArg is a string argument that names a hook: Name is the hook's name
// (form_alter for alter('form')), Text what the string holds and Partial the
// part of it before the cursor. Attribute is set for #[Hook('…')], where a
// hook's full name is written and completion offers every documented hook.
type HookArg struct {
	Name      string
	Text      string
	Partial   string
	Quote     string
	Attribute bool
}

// HookNameArg recognizes a string argument that names a hook:
//
//   - the hook of #[Hook('…')] (or hook: '…'), whose class name
//     resolveClass resolves;
//   - the hook of a ModuleHandlerInterface's invokeAll(), invoke(),
//     invokeAllWith(), hasImplementations() and their deprecated forms;
//   - the type of its alter() and alterDeprecated(), or a ThemeManagerInterface's
//     alter(), alone or in an array of types: the hook is <type>_alter.
//
// receiverType tells a method call's receiver's type; a receiver whose type
// it can't tell is not taken for a module handler.
func HookNameArg(index *symbols.Index, arg ast.CallArg, resolveClass func(string) string, receiverType func(ast.Expr) string) (HookArg, bool) {
	if arg.Value != ast.ArgString {
		return HookArg{}, false
	}
	out := HookArg{Name: arg.Text, Text: arg.Text, Partial: arg.Partial, Quote: arg.Quote}
	if arg.Attribute {
		if arg.InArray || !token.EqualFold(strings.TrimPrefix(resolveClass(arg.Class), `\`), HookAttributeFQN) ||
			!(arg.Name == "hook" || arg.Name == "" && arg.Index == 0) {
			return HookArg{}, false
		}
		out.Attribute = true
		return out, true
	}
	if arg.Receiver == nil || arg.Static || receiverType == nil {
		return HookArg{}, false
	}
	want, ok := moduleHandlerHookArgs[strings.ToLower(arg.Method)]
	if !ok || !(arg.Name == want.name || arg.Name == "" && arg.Index == want.position) || arg.InArray && !want.alter {
		return HookArg{}, false
	}
	owner := strings.TrimPrefix(receiverType(arg.Receiver), `\`)
	if owner == "" {
		return HookArg{}, false
	}
	switch {
	case index.IsSubtypeOf(owner, moduleHandlerFQN):
	case want.alter && want.position == 0 && index.IsSubtypeOf(owner, themeManagerFQN):
	default:
		return HookArg{}, false
	}
	if want.alter {
		out.Name = AlterHook(arg.Text)
	}
	return out, true
}
