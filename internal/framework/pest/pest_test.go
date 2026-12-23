package pest

import (
	"slices"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

const (
	config  = "file:///app/tests/Pest.php"
	feature = "file:///app/tests/Feature/Auth/LoginTest.php"
	unit    = "file:///app/tests/Unit/MathTest.php"
)

func TestBindings(t *testing.T) {
	const imports = "<?php\nuse Tests\\TestCase;\nuse Tests\\Signs;\n"
	tests := []struct {
		name          string
		config, own   string // tests/Pest.php and LoginTest.php
		feature, unit []string
	}{
		{name: "pest() with in()", config: imports + `pest()->extend(TestCase::class)->use(Signs::class)->in('Feature');`, feature: []string{`Tests\TestCase`, `Tests\Signs`}},
		{name: "uses() with in()", config: imports + `uses(TestCase::class, Signs::class)->group('x')->in('Feature', 'Nope');`, feature: []string{`Tests\TestCase`, `Tests\Signs`}},
		{name: "the other names, any case, and strings", config: `<?php \PEST()->extends('Tests\TestCase')->uses('\Tests\Signs')->In("Feature");`, feature: []string{`Tests\TestCase`, `Tests\Signs`}},
		{name: "in a namespace", config: `<?php namespace Tests; \uses(TestCase::class, namespace\Signs::class)->in('Feature');`, feature: []string{`Tests\TestCase`, `Tests\Signs`}},
		{name: "a deeper directory", config: `<?php uses(A::class)->in('Feature/Auth');`, feature: []string{"A"}},
		{name: "a file", config: `<?php uses(A::class)->in('Feature/Auth/LoginTest.php');`, feature: []string{"A"}},
		{name: "part of a name", config: `<?php uses(A::class)->in('Feat', 'Feature/Auth/Login', 'Feature/Auth/LoginTest.php/x');`},
		{name: "a pattern", config: `<?php uses(A::class)->in('F*', '*/Mat?Test.php');`, feature: []string{"A"}, unit: []string{"A"}},
		{name: "a bad pattern", config: `<?php uses(A::class)->in('[');`},
		{name: "__DIR__", config: `<?php uses(A::class)->in(__DIR__); uses(B::class)->in(__DIR__ . '/Unit');`, feature: []string{"A"}, unit: []string{"A", "B"}},
		{name: "an absolute path, and a parent", config: `<?php uses(A::class)->in('/app/tests/Unit'); uses(B::class)->in('../tests/Feature');`, feature: []string{"B"}, unit: []string{"A"}},
		{name: "a path that can't be told", config: `<?php uses(A::class)->in($dir, __DIR__ . $dir, __DIR__ + 'Feature', __FILE__);`},
		{name: "several calls add up", config: `<?php uses(A::class)->in('Feature'); pest()->use(B::class, a::class)->in('Feature');`, feature: []string{"A", "B"}},
		{name: "pest() without in() is for the whole directory", config: `<?php pest()->extend(A::class);`, feature: []string{"A"}, unit: []string{"A"}},
		{name: "uses() without in() is for Pest.php alone", config: `<?php uses(A::class);`},
		{name: "the test file's own come first", config: `<?php uses(A::class)->in('Feature');`, own: `<?php uses(B::class); pest()->use(C::class);`, feature: []string{"B", "C", "A"}},
		{name: "nothing to bind", config: `<?php uses()->in('Feature'); pest()->in('Feature'); uses($x, self::NAME, $y::class, ...$z)->in('Feature'); expect()->extend('x', fn () => 1); $x->uses(A::class); $f(A::class); /* uses( */`},
		{name: "unfinished", config: `<?php uses(; pest()->; uses(A::class)->in(; pest()->extend(`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := NewBindings()
			b.IndexFile(feature, tt.own, nil)
			b.IndexFile(config, tt.config, nil)
			if got := b.For(feature); !slices.Equal(got, tt.feature) {
				t.Errorf("Feature: %v, want %v", got, tt.feature)
			}
			if got := b.For(unit); !slices.Equal(got, tt.unit) {
				t.Errorf("Unit: %v, want %v", got, tt.unit)
			}
		})
	}
}

func TestBindingsFollowEdits(t *testing.T) {
	b := NewBindings()
	if b.IndexFile(config, "<?php echo 1;", nil) {
		t.Error("a file that binds nothing says it changed something")
	}
	src := "<?php uses(A::class)->in('Feature');"
	if !b.IndexFile(config, src, parser.ParseFile(src, token.Latest)) || !slices.Equal(b.For(feature), []string{"A"}) {
		t.Errorf("after the first read: %v", b.For(feature))
	}
	if !b.IndexFile(config, "<?php uses(B::class)->in('Feature');", nil) || !slices.Equal(b.For(feature), []string{"B"}) {
		t.Errorf("after an edit: %v", b.For(feature))
	}
	if !b.IndexFile(config, "", nil) || b.For(feature) != nil {
		t.Errorf("after it is deleted: %v", b.For(feature))
	}
	if b.IndexFile(config, "", nil) {
		t.Error("removing it again says it changed something")
	}
}

func TestBindingsOfNoFile(t *testing.T) {
	var none *Bindings
	if none.IndexFile(config, "<?php uses(A::class);", nil) || none.For(config) != nil {
		t.Error("a nil index should know nothing")
	}
	b := NewBindings()
	b.IndexFile(config, "<?php uses(A::class)->in('Feature');", nil)
	if b.IndexFile("untitled:Untitled-1", "<?php uses(A::class);", nil) || b.For("untitled:Untitled-1") != nil {
		t.Error("a document that is no file has no directory")
	}
}

const pestFunctions = `<?php
namespace { function it($d, $c = null) {} function beforeEach($c = null) {} function describe($d, $c) {} function beforeAll($c) {} function uses(...$c) {} }
namespace Tests { class TestCase {} trait Signs {} }
namespace PHPUnit\Framework { class TestCase {} }`

func TestClosureThis(t *testing.T) {
	const vendor = "file:///app/vendor/pestphp/pest/src/Functions.php"
	tests := []struct {
		name, functions, config, src, want string
	}{
		{"it", vendor, `<?php uses(Tests\TestCase::class)->in('Feature');`, `it('x', function () {});`, `Tests\TestCase`},
		{"any case", vendor, `<?php uses(tests\testcase::class)->in('Feature');`, `\IT('x', fn () => 1);`, `Tests\TestCase`},
		{"with traits", vendor, `<?php uses(Tests\Signs::class, Tests\TestCase::class)->in('Feature');`, `beforeEach(function () {});`, `Tests\TestCase&Tests\Signs`},
		{"traits alone", vendor, `<?php uses(Tests\Signs::class)->in('Feature');`, `it('x', function () {});`, `PHPUnit\Framework\TestCase&Tests\Signs`},
		{"nothing bound", vendor, ``, `it('x', function () {});`, `PHPUnit\Framework\TestCase`},
		{"an unknown class", vendor, `<?php uses(Gone::class)->in('Feature');`, `it('x', function () {});`, `Gone`},
		{"describe", vendor, `<?php uses(Tests\TestCase::class)->in('Feature');`, `describe('x', function () {});`, ``},
		{"beforeAll", vendor, `<?php uses(Tests\TestCase::class)->in('Feature');`, `beforeAll(function () {});`, ``},
		{"another it()", "file:///app/src/functions.php", `<?php uses(Tests\TestCase::class)->in('Feature');`, `it('x', function () {});`, ``},
		{"no Pest", "", ``, `it('x', function () {});`, ``},
		{"Pest not installed", "", `<?php uses(Tests\TestCase::class)->in('Feature');`, `it('x', function () {});`, `Tests\TestCase`},
		{"a hook of uses()", vendor, ``, `uses(Tests\TestCase::class)->beforeEach(function () {})->in('Unit');`, `Tests\TestCase`},
		{"a hook of pest()", vendor, ``, `pest()->afterEach(function () {});`, `PHPUnit\Framework\TestCase`},
		{"another method of uses()", vendor, ``, `uses(Tests\TestCase::class)->beforeAll(function () {});`, ``},
		{"a method of something else", vendor, ``, `$x->beforeEach(function () {}); foo()->afterEach(function () {});`, ``},
		{"a method called by an expression", vendor, ``, `uses(Tests\TestCase::class)->{'before' . 'Each'}(function () {});`, ``},
		{"a static call", vendor, ``, `Suite::it('x', function () {});`, ``},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			idx := symbols.NewIndex()
			if tt.functions != "" {
				idx.IndexFileWithSource(tt.functions, pestFunctions, symbols.SourceVendor)
			}
			b := NewBindings()
			b.IndexFile(config, tt.config, nil)
			engine := resolve.NewEngine(idx)
			engine.ClosureThis = b.ClosureThis
			src := "<?php\n" + tt.src
			file := parser.ParseFile(src, token.Latest)
			var got string
			ast.Walk(file.Tree, func(n ast.Node) bool {
				var call ast.Expr
				switch n := n.(type) {
				case *ast.Call:
					call = n
				case *ast.MethodCall:
					call = n
				case *ast.StaticCall:
					call = n
				default:
					return true
				}
				site := resolve.ClosureThisSite{URI: feature, File: file, Call: call, Source: src}
				if c, ok := call.(*ast.Call); ok {
					if name, ok := c.Callee.(*ast.ConstFetch); ok {
						site.Callee = engine.Resolver().CalledFunction(name.Bounds().Text(src), file.NamespaceAt(1, 0))
					}
				}
				if rt := b.ClosureThis(engine.Resolver(), site); got == "" {
					got = rt.FullString()
				}
				return true
			})
			if got != tt.want {
				t.Errorf("$this is %q, want %q", got, tt.want)
			}
		})
	}
}
