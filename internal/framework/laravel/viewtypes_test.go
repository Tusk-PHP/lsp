package laravel

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func typeOf(in TypedInputs, name string) string {
	for _, v := range in.Vars {
		if v.Name == name {
			return v.Type
		}
	}
	return ""
}

func TestViewVariablesPassedFromPHPAreTypedWhereTheyArePassed(t *testing.T) {
	controller := "file:///app/app/Http/Controllers/UserController.php"
	idx := symbols.NewIndex()
	idx.IndexFile(controller, controllerSrc)
	data := NewViewData("/app")
	data.IndexFile(controller, controllerSrc)
	types := &ViewTypes{
		Index: idx,
		Data:  data,
		Resolve: func(expr, _ string, file *parser.FileNode, _, _ int) string {
			if expr == "$user" && file != nil && file.Namespace == `App\Http\Controllers` {
				return `App\Models\User`
			}
			return ""
		},
	}

	in := types.For("file:///app/resources/views/users/show.blade.php")
	if got := typeOf(in, "user"); got != `App\Models\User` {
		t.Errorf("$user is typed in the controller that passes it: got %q", got)
	}
	if got := typeOf(in, "count"); got != "int" {
		t.Errorf("a literal is typed without resolving: got %q", got)
	}
}

func TestComponentPropertiesAreTypedAgainstTheirFilesImports(t *testing.T) {
	component := "file:///app/app/View/Components/Receipt.php"
	src := `<?php
namespace App\View\Components;

use App\Models\Order;
use Illuminate\View\Component;

class Receipt extends Component
{
    public Order $order;

    public function render()
    {
        return view('components.receipt');
    }
}
`
	idx := symbols.NewIndex()
	idx.IndexFile("file:///app/vendor/Component.php", "<?php\nnamespace Illuminate\\View;\nabstract class Component {}\n")
	idx.IndexFile(component, src)
	data := NewViewData("/app")
	data.IndexFile(component, src)
	types := &ViewTypes{Index: idx, Data: data}

	if got := typeOf(types.For("file:///app/resources/views/components/receipt.blade.php"), "order"); got != `App\Models\Order` {
		t.Errorf("the component's $order is the imported Order: got %q", got)
	}
}

func TestLiteralType(t *testing.T) {
	cases := map[string]string{
		"":                    "",
		"  ":                  "",
		"42":                  "int",
		"-42":                 "int",
		"+42":                 "int",
		"1_000":               "int",
		"0x1F":                "int",
		"0b101":               "int",
		"0o17":                "int",
		"017":                 "int",
		"9223372036854775808": "float",
		"1.5":                 "float",
		".5":                  "float",
		"-.5":                 "float",
		"1e3":                 "float",
		"1_000.5":             "float",
		"'a'":                 "string",
		`"a"`:                 "string",
		`"a $b"`:              "string",
		"<<<EOT\nx\nEOT":      "string",
		"'a' . $b":            "string",
		"$b . 'a'":            "string",
		"true":                "bool",
		"FALSE":               "bool",
		`\true`:               "bool",
		"null":                "null",
		"[1, 2]":              "array",
		"array(1)":            "array",
		"-'a'":                "",
		"!1":                  "",
		"$x":                  "",
		"FOO":                 "",
		"1 +":                 "",
		"1; 2":                "",
		"foo()":               "",
		"echo 1":              "",
		"1 + 2":               "",
	}
	for expr, want := range cases {
		if got := literalType(expr); got != want {
			t.Errorf("literalType(%q) = %q, want %q", expr, got, want)
		}
	}
}

func TestViewVariableTypesKeepUnionsInsideGenericsAndParentheses(t *testing.T) {
	passed := map[string]string{
		"$a": "array<int|string, User>|null",
		"$b": "Collection<int, A|B>",
		"$c": "(A&B)|null",
		"$d": "array<int, Collection<int, A|B>>",
	}
	const controller = "file:///app/app/Http/Controllers/HomeController.php"
	const src = "<?php\nreturn view('home', ['a' => $a, 'b' => $b, 'c' => $c, 'd' => $d]);"
	d := NewViewData("/app")
	d.IndexFile(controller, src)
	vt := &ViewTypes{
		Index: symbols.NewIndex(),
		Data:  d,
		Read: func(uri string) string {
			if uri == controller {
				return src
			}
			return ""
		},
		Resolve: func(expr, _ string, _ *parser.FileNode, _, _ int) string {
			return passed[expr]
		},
	}
	want := map[string]string{
		"a": "array<int | string, User>|null",
		"b": "Collection<int, A | B>",
		"c": "(A & B)|null",
		"d": "array<int, Collection<int, A | B>>",
	}
	got := map[string]string{}
	for _, v := range vt.For("file:///app/resources/views/home.blade.php").Vars {
		got[v.Name] = v.Type
	}
	for name, w := range want {
		if got[name] != w {
			t.Errorf("$%s passed as %q: type %q, want %q", name, passed["$"+name], got[name], w)
		}
	}
}

func TestQualifyResolvesOnlyTheNamesOfAUnion(t *testing.T) {
	const uri = "file:///app/app/View/Components/Card.php"
	vt := &ViewTypes{Index: symbols.NewIndex(), Read: func(string) string {
		return "<?php\nnamespace App\\View\\Components;\nuse App\\Models\\User;\n"
	}}
	for typ, want := range map[string]string{
		"User|null":                    `App\Models\User|null`,
		"?User":                        `?App\Models\User`,
		`\Other\Thing|Local`:           `Other\Thing|App\View\Components\Local`,
		"array<int|string, User>|User": `array<int | string, User>|App\Models\User`,
		"(User&Countable)|null":        "(User & Countable)|null",
		"int|User":                     `int|App\Models\User`,
		"string":                       "string",
	} {
		st := &typingState{visiting: map[string]bool{}, files: map[string]siteFile{}}
		if got := vt.qualify(typ, uri, st); got != want {
			t.Errorf("qualify(%q) = %q, want %q", typ, got, want)
		}
	}
}
