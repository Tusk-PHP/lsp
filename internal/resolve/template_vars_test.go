package resolve

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// Engine.TemplateVar types a variable read in a template's own scope that
// the template never assigns, only for a request started on that file.
func TestTemplateVarTypesUnassignedFileScopeVariables(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///order.php", "<?php\nclass Order { public function id() {} }\nclass Other {}\n")
	const uri = "file:///templates/order.php"
	var asked []string
	e := NewEngine(idx)
	e.TemplateVar = func(r *Resolver, u, name string) ResolvedType {
		asked = append(asked, u+" "+name)
		if u == uri && name == "$order" {
			return ResolvedType{FQN: "Order"}
		}
		return ResolvedType{}
	}
	typeAt := func(r func(src string) *Resolver, src string) string {
		t.Helper()
		lines := SplitLines(src)
		file := parser.ParseFile(src, token.Latest)
		for i, l := range lines {
			if c := strings.Index(l, "$order->id"); c >= 0 {
				return r(src).ResolveVariableTypeTyped("$order", lines, textpos.Position{Line: i, Character: c + 1}, file).FullString()
			}
		}
		t.Fatal("no $order->id in the source")
		return ""
	}
	inTemplate := func(src string) *Resolver { return e.ResolverFor(uri, src) }

	cases := []struct {
		name, src string
		resolver  func(string) *Resolver
		want      string
	}{
		{"passed in", "<?php\n?><p><?php echo $order->id(); ?></p>\n", inTemplate, "Order"},
		{"a docblock in the template wins", "<?php\n/** @var Other $order */\necho $order->id();\n", inTemplate, "Other"},
		{"assigned in the template", "<?php\n$order = new Other();\necho $order->id();\n", inTemplate, "Other"},
		{"assigned later in the template", "<?php\nif ($x) { echo $order->id(); }\n$order = 1;\n", inTemplate, ""},
		{"inside a function", "<?php\nfunction f() { echo $order->id(); }\n", inTemplate, ""},
		{"a request that doesn't know the file", "<?php\necho $order->id();\n", func(string) *Resolver { return e.Resolver() }, ""},
		{"another file's text", "<?php\necho $order->id();\n", func(string) *Resolver { return e.ResolverFor(uri, "<?php\n") }, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := typeAt(tc.resolver, tc.src); got != tc.want {
				t.Errorf("$order = %q, want %q", got, tc.want)
			}
		})
	}
	for _, a := range asked {
		if a != uri+" $order" {
			t.Errorf("the hook was asked %q", a)
		}
	}
}

func TestResolverInFileMovesAndRestores(t *testing.T) {
	r := NewEngine(symbols.NewIndex()).ResolverFor("file:///a.php", "a")
	back := r.InFile("file:///b.php", "b")
	if r.uri != "file:///b.php" || r.uriSource != "b" {
		t.Fatalf("InFile: %q %q", r.uri, r.uriSource)
	}
	back()
	if r.uri != "file:///a.php" || r.uriSource != "a" || r.Cuts() != 0 {
		t.Errorf("back: %q %q, %d cuts", r.uri, r.uriSource, r.Cuts())
	}
}

func TestArrayShapeAndGeneralized(t *testing.T) {
	shape := ArrayShape([]ShapeEntry{{Key: "a", Type: ResolvedType{FQN: "int"}}, {Key: "b", Type: ResolvedType{FQN: "string"}, Optional: true}})
	if got := shape.FullString(); got != "array{a: int, b?: string}" {
		t.Errorf("shape = %q", got)
	}
	if got := (ResolvedType{FQN: "bool", Literal: "false"}).Generalized(); got.Literal != "" || got.FQN != "bool" {
		t.Errorf("Generalized = %+v", got)
	}
}

// A variable assigned from a template variable is cached apart for requests
// that know the template and those that don't, whichever comes first.
func TestTemplateVarAnswersStayWithTheirRequests(t *testing.T) {
	const uri = "file:///templates/order.php"
	const src = "<?php\n$items = $order->me();\necho $items;\n"
	for _, plainFirst := range []bool{true, false} {
		idx := symbols.NewIndex()
		idx.IndexFile("file:///order.php", "<?php\nclass Order { /** @return static */ public function me() {} }\n")
		e := NewEngine(idx)
		e.TemplateVar = func(r *Resolver, u, name string) ResolvedType {
			if u == uri && name == "$order" {
				return ResolvedType{FQN: "Order"}
			}
			return ResolvedType{}
		}
		lines := SplitLines(src)
		file := parser.ParseFile(src, token.Latest)
		at := textpos.Position{Line: 2, Character: 6}
		plain := func() string { return e.Resolver().ResolveVariableTypeTyped("$items", lines, at, file).FullString() }
		inTemplate := func() string {
			return e.ResolverFor(uri, src).ResolveVariableTypeTyped("$items", lines, at, file).FullString()
		}
		var gotPlain, gotTemplate string
		if plainFirst {
			gotPlain, gotTemplate = plain(), inTemplate()
		} else {
			gotTemplate, gotPlain = inTemplate(), plain()
		}
		if gotPlain != "" || gotTemplate != "Order" {
			t.Errorf("plain first %v: plain %q, template %q", plainFirst, gotPlain, gotTemplate)
		}
	}
}
