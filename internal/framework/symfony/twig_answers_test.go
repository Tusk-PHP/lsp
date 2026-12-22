package symfony

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/ast"
)

// twigShop is a project whose template a.html.twig gets product (a
// Product), related (an array of them), user, box, either (a Product or a
// User), info (an array shape) and unknown (of no known type).
func twigShop(t testing.TB) (uri string, types *TwigTypes, r *resolve.Resolver) {
	root, types, r := twigProject(t, map[string]string{
		"templates/a.html.twig":     "",
		"config/packages/twig.yaml": "twig:\n    globals:\n        site: 'Shop'\n",
		"src/C.php": `<?php
namespace App;
use App\Entity\{Product, User, Box};
class C extends \Symfony\Bundle\FrameworkBundle\Controller\AbstractController {
    /** @param Product|User $either */
    function f(Product $product, User $user, Box $box, $either, $unknown) {
        $this->render('a.html.twig', [
            'product' => $product, 'related' => $product->getRelated(), 'user' => $user, 'box' => $box,
            'either' => $either, 'info' => ['total' => 1, 'owner' => $user], 'unknown' => $unknown,
        ]);
    }
}`,
	})
	return twigFile(root, "templates/a.html.twig"), types, r
}

// cursor takes the ^ out of a template and returns where it was.
func cursor(src string) (string, textpos.Position) {
	at := strings.Index(src, "^")
	line, col := ast.NewLines(src).Position(uint32(at))
	return src[:at] + src[at+1:], textpos.Position{Line: line, Character: col}
}

const (
	twigPassed  = "product related user box either info unknown"
	twigAlways  = "site app"
	twigAll     = twigPassed + " " + twigAlways
	productItem = "sku name price active stock owner related priceIn()"
	loopItem    = "index index0 revindex revindex0 first last length parent"
)

func TestTwigCompletion(t *testing.T) {
	uri, types, r := twigShop(t)
	tests := []struct{ name, src, want string }{
		{"a half-typed variable", "{{ prod^ }}", twigAll},
		{"nothing typed", "{{ ^ }}", twigAll},
		{"a tag that isn't closed", "{{ ^", twigAll},
		{"a tag that isn't closed before another", "{{ ^\n{% if product %}", twigAll},
		{"trimmed tags", "{{- ^ -}}", twigAll},
		{"in an if", "{% if ^ %}", twigAll},
		{"after not", "{% if not ^ %}", twigAll},
		{"after an operator", "{{ product.price > ^ }}", twigAll},
		{"after and", "{% if product and pro^ %}", twigAll},
		{"after starts with", "{% if user.email starts with ^ %}", twigAll},
		{"after has every", "{% if related has every ^ %}", twigAll},
		{"after matches", "{% if user.email matches ^ %}", twigAll},
		{"in a call", "{{ path('x', ^) }}", twigAll},
		{"in a hash's value", "{{ path('x', {id: ^}) }}", twigAll},
		{"in a list", "{{ [product, ^] }}", twigAll},
		{"what include passes", "{% include 'x' with ^ %}", twigAll},
		{"over text and comments", "{# {% for x in y %} #} <b>{ {{ ^ }}", twigAll},

		{"outside tags", "prod^", ""},
		{"in a comment", "{# {{ ^ }} #}", ""},
		{"in verbatim", "{% verbatim %}{{ ^ }}{% endverbatim %}", ""},
		{"in a string", "{{ 'pro^' }}", ""},
		{"in a number", "{{ 12^ }}", ""},
		{"a filter", "{{ product|^ }}", ""},
		{"a half-typed filter", "{{ product|up^ }}", ""},
		{"a test", "{% if product is ^ %}", ""},
		{"a negated test", "{% if product is not ^ %}", ""},
		{"after a value", "{{ product ^ }}", ""},
		{"after a string", "{{ 'a' ^ }}", ""},
		{"after a member", "{{ product.name ^ }}", ""},
		{"a hash's key", "{{ { ^ } }}", ""},
		{"a hash's next key", "{{ { a: 1, b^: 1 } }}", ""},
		{"a tag's name", "{% ^ %}", ""},
		{"a for's variable", "{% for ^ in related %}", ""},
		{"a set's variable", "{% set ^ = 1 %}", ""},
		{"a block's name", "{% block ^ %}", ""},
		{"an end tag", "{% endblock ^ %}", ""},
		{"a macro's name", "{% macro ^ %}", ""},
		{"an import's name", "{% import 'x' as ^ %}", ""},
		{"after only", "{% include 'x' with product only ^ %}", ""},
		{"a member of a string", "{{ 'a'.^ }}", ""},

		{"a variable's members", "{{ product.^ }}", productItem},
		{"half-typed members", "{{ product.na^ }}", productItem},
		{"null-safe", "{{ product?.^ }}", productItem},
		{"a member's members", "{{ product.price.^ }}", "amount currency"},
		{"a getter by its full name", "{{ product.getPrice.^ }}", "amount currency"},
		{"a call's members", "{{ product.priceIn('EUR').^ }}", "amount currency"},
		{"an item's members", "{{ related[0].price.^ }}", "amount currency"},
		{"an item by a variable", "{{ related[i].^ }}", productItem},
		{"an item by its name", "{{ related.first.^ }}", productItem},
		{"brackets", "{{ (product).^ }}", productItem},
		{"in a call's arguments", "{{ max(1, product.price.^) }}", "amount currency"},
		{"an array's fields", "{{ info.^ }}", "total owner"},
		{"a field's members", "{{ info['owner'].^ }}", "email"},
		{"either of two classes", "{{ either.^ }}", productItem + " email"},
		{"ArrayAccess", "{{ box['x'].^ }}", "amount currency"},
		{"app", "{{ app.^ }}", "user debug"},
		{"app's user", "{{ app.user.^ }}", "email"},
		{"an unknown type's members", "{{ unknown.^ }}", ""},
		{"an unknown variable's members", "{{ missing.^ }}", ""},
		{"an unknown member's members", "{{ product.missing.^ }}", ""},
		{"a private member's members", "{{ product.secret.^ }}", ""},
		{"a function's members", "{{ product().^ }}", ""},
		{"a filter's members", "{{ (product|first).^ }}", ""},
		{"a sum's members", "{{ (product + product).^ }}", ""},
		{"an arrow function's parameter", "{{ related|map(product => product.^) }}", ""},
		{"an arrow function's parameters", "{{ related|sort((product, user) => user.^) }}", ""},
		{"a bracket that isn't open", "{{ ).^ }}", ""},
		{"a bracket after a value that isn't open", "{{ product).^ }}", ""},
		{"after a list's bracketed item", "{{ f((1), {a: [2]}, ^) }}", twigAll},
		{"a hash's numbered key", "{% set h = { 1: user, b: product } %}{{ h.^ }}", "b"},
		{"an escaped quote", "{{ 'it\\'s' ~ product.^ }}", productItem},
		{"a string open over a line", "{{ 'it\n{{ product.^ }}", productItem},
		{"a variable outside a macro", "{% macro input(name) %}{{ product.^ }}", ""},
		{"nothing's members", "{{ .^ }}", ""},

		{"a loop's variable", "{% for item in related %}{{ item.^ }}", productItem},
		{"a loop's variables", "{% for item in related %}{{ ^ }}", "item loop " + twigAll},
		{"a loop with a key", "{% for id, item in related %}{{ ^ }}", "id item loop " + twigAll},
		{"loop", "{% for item in related %}{{ loop.^ }}", loopItem},
		{"after a loop", "{% for item in related %}{% endfor %}{{ ^ }}", twigAll},
		{"a loop's else", "{% for item in related %}{% else %}{{ ^ }}", twigAll},
		{"an if's else in a loop", "{% for item in related %}{% if item %}{% else %}{{ item.^ }}", productItem},
		{"nested loops", "{% for a in related %}{% for b in a.related %}{{ b.^ }}", productItem},
		{"a half-typed loop", "{% for %}{{ ^ }}", twigAll},
		{"a loop over an unknown", "{% for item in unknown %}{{ item.^ }}", ""},
		{"in the loop's own tag", "{% for item in product.^ %}", productItem},

		{"a set", "{% set p = product %}{{ p.^ }}", productItem},
		{"a set's variable is known", "{% set p = product %}{{ ^ }}", twigPassed + " p " + twigAlways},
		{"two sets in one", "{% set p, u = product, user %}{{ u.^ }}", "email"},
		{"a set with too few values", "{% set p, u = product %}{{ u.^ }}", ""},
		{"a set again", "{% set p = product %}{% set p = user %}{{ p.^ }}", "email"},
		{"a set over what is passed", "{% set product = user %}{{ product.^ }}", "email"},
		{"a set in an if", "{% set p = user %}{% if x %}{% set p = product.price %}{% endif %}{{ p.^ }}", "email amount currency"},
		{"a new set in an if", "{% if x %}{% set p = user %}{% endif %}{{ p.^ }}", "email"},
		{"a new set in a loop", "{% for i in related %}{% set p = user %}{% endfor %}{{ p.^ }}", ""},
		{"a set of a filter", "{% set p = product|first %}{{ p.^ }}", ""},
		{"a set of a list", "{% set l = [user] %}{{ l[0].^ }}", "email"},
		{"a set of a list with an unknown", "{% set l = [user, x] %}{{ l[0].^ }}", ""},
		{"a set of an empty list", "{% set l = [] %}{{ l[0].^ }}", ""},
		{"a set of a hash", "{% set h = { a: 1, 'b': user, product, (c): 1 } %}{{ h.^ }}", "a b product"},
		{"a set of an empty hash", "{% set h = {} %}{{ h.^ }}", ""},
		{"a hash's field's members", "{% set h = { u: user, product } %}{{ h.product.^ }}", productItem},
		{"half-typed brackets", "{% set l = [user %}{% set m = user[ %}{% set f = f(user %}{% set s %}{{ l.^ }}", ""},
		{"literals", "{% set a, b, c, d = 1, 1.5, true, 'x' %}{{ a.^ }}", ""},

		{"in a block", "{% set p = user %}{% block body %}{{ p.^ }}", "email"},
		{"set in a block", "{% block body %}{% set p = user %}{% endblock %}{{ p.^ }}", ""},
		{"set again in a block", "{% block body %}{% set product = user %}{% endblock %}{{ product.^ }}", productItem},
		{"a short block", "{% block title 'x' %}{% set p = user %}{% endblock %}{{ p.^ }}", "email"},
		{"with", "{% with { u: user, 'a-b': 1 } %}{{ ^ }}", "u " + twigAll},
		{"with only", "{% with { u: user } only %}{{ ^ }}", "u " + twigAlways},
		{"after with", "{% with { u: user } %}{% endwith %}{{ u.^ }}", ""},
		{"an embed", "{% embed 'x' with { u: user } only %}{% block a %}{{ ^ }}", "u " + twigAlways},
		{"an embed that passes nothing", "{% embed 'x' %}{% block a %}{{ ^ }}", twigAll},
		{"a macro sees its arguments", "{% macro input(name, value = 'x') %}{{ ^ }}", "name value " + twigAlways},
		{"after a macro", "{% macro input(name) %}{% endmacro %}{{ ^ }}", twigAll},
		{"an import", "{% import 'x' as forms %}{{ ^ }}", twigPassed + " forms " + twigAlways},
		{"an end tag alone", "{% endfor %}{{ ^ }}", twigAll},
		{"an end tag that is missing", "{% block a %}{% for x in related %}{% endblock %}{{ ^ }}", twigAll},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src, pos := cursor(tt.src)
			got, ok := types.CompletionsAt(r, uri, src, pos)
			names := make([]string, len(got.Items))
			for i, item := range got.Items {
				names[i] = item.Name
				if item.Call {
					names[i] += "()"
				}
			}
			if strings.Join(names, " ") != tt.want || ok != (tt.want != "") {
				t.Errorf("%s\n got %v (%v)\nwant %s", tt.src, names, ok, tt.want)
			}
		})
	}
}

// A completion replaces the whole name the cursor is in.
func TestTwigCompletionRange(t *testing.T) {
	uri, types, r := twigShop(t)
	for src, want := range map[string]string{
		"{{ pro^duct }}": "product", "{{ ^product }}": "product", "{{ product.^name }}": "name", "{{ product.na^me }}": "name", "{{ product. ^ }}": "",
	} {
		src, pos := cursor(src)
		got, ok := types.CompletionsAt(r, uri, src, pos)
		if text := src[got.Range.Start.Character:got.Range.End.Character]; !ok || text != want {
			t.Errorf("%s at %d replaces %q, want %q", src, pos.Character, text, want)
		}
	}
}

func TestTwigTarget(t *testing.T) {
	uri, types, r := twigShop(t)
	tests := []struct{ src, want string }{
		{"{{ prod^uct.name }}", "variable: Product @C.php:7"},
		{"{{ product^ }}", "variable: Product @C.php:7"},
		{"{{ unknown^ }}", "variable: ? @C.php:8"},
		{"{{ site^ }}", "variable: string @twig.yaml:2"},
		{"{{ app^.user }}", `variable: Symfony\Bridge\Twig\AppVariable`},
		{"{{ product.name^ }}", "Product::getName string"},
		{"{{ product.getName^() }}", "Product::getName string"},
		{"{{ product.GETNAME^ }}", "Product::getName string"},
		{"{{ product.active^ }}", "Product::isActive bool"},
		{"{{ product.stock^ }}", "Product::hasStock bool"},
		{"{{ product.owner^.email }}", "Product::owner User"},
		{"{{ product.sku^ }}", "Product::$sku string"},
		{"{{ product.sku^() }}", ""},
		{"{{ product.count^ }}", ""},
		{"{{ product.secret^ }}", ""},
		{"{{ either.email^ }}", "User::$email string"},
		{"{{ info.total^ }}", "int"},
		{"{{ product|name^ }}", ""},
		{"{{ product^() }}", ""},
		{"{{ missing^ }}", ""},
		{"{{ true^ }}", ""},
		{"{{ 'product^' }}", ""},
		{"{{ 1 +^ 2 }}", ""},
		{"product^", ""},
		{"{% if product is product^ %}", ""},
		{"{% if product an^d user %}", ""},
		{"{% if^ product %}", ""},
		{"{{ { product^: 1 } }}", ""},
		{"{{ { product^ } }}", "variable: Product @C.php:7"},
		{"{{ x ? product^ : user }}", "variable: Product @C.php:7"},
		{"{{ date(product^: 1) }}", ""},
		{"{{ date(product^=1) }}", ""},
		{"{{ related|map(product^ => 1) }}", ""},
		{"{% include 'x' with^ info %}", ""},
		{"{% for item^ in related %}", "variable: Product @a.html.twig:0"},
		{"{% for id^, item in related %}", "variable: string @a.html.twig:0"},
		{"{% for item in^ related %}", ""},
		{"{% for item in related^ %}", "variable: array<string, Product> @C.php:7"},
		{"{% for item in related %}{{ loop.index^ }}", "int"},
		{"{% set p^ = product %}", "variable: Product @a.html.twig:0"},
		{"{% set p^ %}x{% endset %}", `variable: Twig\Markup @a.html.twig:0`},
		{"{% import 'x' as forms^ %}", "variable: ? @a.html.twig:0"},
		{"{% macro input(name^) %}", "variable: ? @a.html.twig:0"},
		{"{% macro input(name) %}{{ name^ }}", "variable: ? @a.html.twig:0"},
		{"{% with { u: user } %}\n{{ u^ }}", "variable: User @a.html.twig:0"},
		{"{% if x %}{% set product = user %}{% endif %}{{ product^ }}", "variable: Product|User @C.php:7 @a.html.twig:0"},
	}
	for _, tt := range tests {
		t.Run(tt.src, func(t *testing.T) {
			src, pos := cursor(tt.src)
			got, ok := types.TargetAt(r, uri, src, pos)
			if ok != (tt.want != "") {
				t.Fatalf("found = %v (%+v), want %q", ok, got, tt.want)
			}
			if !ok {
				return
			}
			var parts []string
			for _, m := range got.Members {
				parts = append(parts, strings.TrimPrefix(m.FQN, `App\Entity\`))
			}
			if got.Variable {
				parts = append(parts, "variable:")
			}
			parts = append(parts, twigTypeString(got.Type))
			for _, site := range got.Sites {
				path, _ := symbols.URIToPath(site.URI)
				parts = append(parts, "@"+path[strings.LastIndex(path, "/")+1:]+":"+string(rune('0'+site.Range.Start.Line)))
			}
			if s := strings.Join(parts, " "); s != tt.want {
				t.Errorf("got  %s\nwant %s", s, tt.want)
			}
			if text := src[len(src)-len(lastLine(src))+got.Range.Start.Character:]; !strings.HasPrefix(text, got.Name) {
				t.Errorf("range starts at %q, want %s", text, got.Name)
			}
		})
	}
}

func lastLine(s string) string { return s[strings.LastIndex(s, "\n")+1:] }

// Nothing is answered, and nothing breaks, without the framework's data.
func TestTwigTypesNil(t *testing.T) {
	var types *TwigTypes
	if _, ok := types.CompletionsAt(nil, "", "{{ x }}", textpos.Position{Character: 4}); ok {
		t.Error("completion without data")
	}
	if _, ok := types.TargetAt(nil, "", "{{ x }}", textpos.Position{Character: 4}); ok {
		t.Error("a target without data")
	}
}

func TestLowerFirstWord(t *testing.T) {
	for name, want := range map[string]string{"Name": "name", "URL": "url", "URLPath": "urlPath", "A": "a", "ATeam": "aTeam"} {
		if got := lowerFirstWord(name); got != want {
			t.Errorf("lowerFirstWord(%s) = %s, want %s", name, got, want)
		}
	}
}

// Any template, however broken, is answered without a panic.
func FuzzTwigAnswers(f *testing.F) {
	uri, types, r := twigShop(f)
	for _, seed := range []string{
		"{% for a, b in related %}{{ a.b[0](x) }}{% endfor %}", "{% set a, b = [1, {c: 2}], (3 %}{{ a }}", "{{ )]}.x }}",
		"{% macro x(a, b = 1) %}{% with {a: 1} only %}{{ a|map((x, y) => x.y) }}", "{% embed %}{% import as x %}{% set = %}{% for in %}",
	} {
		f.Add(seed, len(seed)/2)
	}
	f.Fuzz(func(t *testing.T, src string, at int) {
		if at < 0 || at > len(src) {
			return
		}
		line, col := ast.NewLines(src).Position(uint32(at))
		pos := textpos.Position{Line: line, Character: col}
		types.CompletionsAt(r, uri, src, pos)
		types.TargetAt(r, uri, src, pos)
	})
}

// A type a template builds out of itself stops growing: each tag here would
// double it.
func TestTwigTypesAreBounded(t *testing.T) {
	uri, types, r := twigShop(t)
	for _, tag := range []string{"{% set a = { x: a, y: a } %}", "{% set a = [[a], [[a]]] %}", "{% if b %}{% set a = { x: a } %}{% endif %}"} {
		src, pos := cursor("{% set a = product %}" + strings.Repeat(tag, 40) + "{{ a^ }}")
		target, ok := types.TargetAt(r, uri, src, pos)
		if size := len(target.Type.FullString()); !ok || size > 50*maxTwigTypeSize {
			t.Errorf("%s: found = %v, a type of %d bytes", tag, ok, size)
		}
	}
}
