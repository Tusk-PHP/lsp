package checks

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/parser/token"
)

const (
	notConstant  = "Constant expression contains invalid operations"
	newElsewhere = "New expressions are not supported in this context"
	notInEnum    = "Enum case value must be compile-time evaluatable"
)

// The messages are PHP's own, from php -l on 7.4 to 8.6. PHP drops the part
// of ?:, ??, && and || it knows it won't need before it looks at the rest, so
// the rule only looks at the part that always runs: A ? 1 : $a is refused
// when A is a constant PHP doesn't know yet, and not reported here. Neither is
// new (B) from 8.1 on, whose parentheses the tree doesn't record.
var constantExpressionCases = []struct {
	expr string
	// value is what PHP says in a constant or a parameter's default, and
	// member in a class constant or a property's default.
	value, member []compileErrorFrom
}{
	{`$a`, always(notConstant), always(notConstant)},
	{`f()`, always(notConstant), always(notConstant)},
	{`A::f()`, always(notConstant), always(notConstant)},
	{`$a->b()`, always(notConstant), always(notConstant)},
	{`new B`, []compileErrorFrom{{token.PHP74, token.PHP80, notConstant}}, []compileErrorFrom{{token.PHP74, token.PHP80, notConstant}, {token.PHP81, token.Latest, newElsewhere}}},
	{`new B(1, $x)`, always(notConstant), []compileErrorFrom{{token.PHP74, token.PHP80, notConstant}, {token.PHP81, token.Latest, newElsewhere}}},
	{`new static`, []compileErrorFrom{{token.PHP74, token.PHP80, notConstant}, {token.PHP81, token.Latest, `"static" is not allowed in compile-time constants`}}, []compileErrorFrom{{token.PHP74, token.PHP80, notConstant}, {token.PHP81, token.Latest, newElsewhere}}},
	{`new self`, []compileErrorFrom{{token.PHP74, token.PHP80, notConstant}}, []compileErrorFrom{{token.PHP74, token.PHP80, notConstant}, {token.PHP81, token.Latest, newElsewhere}}},
	{`new $c`, []compileErrorFrom{{token.PHP74, token.PHP80, notConstant}, {token.PHP81, token.Latest, `Cannot use dynamic class name in constant expression`}}, []compileErrorFrom{{token.PHP74, token.PHP80, notConstant}, {token.PHP81, token.Latest, newElsewhere}}},
	{`new class {}`, []compileErrorFrom{{token.PHP74, token.PHP80, notConstant}, {token.PHP81, token.Latest, `Cannot use anonymous class in constant expression`}}, []compileErrorFrom{{token.PHP74, token.PHP80, notConstant}, {token.PHP81, token.Latest, newElsewhere}}},
	{expr: `A::B`},
	{expr: `A::class`},
	{`static::B`, always(`"static::" is not allowed in compile-time constants`), always(`"static::" is not allowed in compile-time constants`)},
	{`static::class`, always(`static::class cannot be used for compile-time class name resolution`), always(`static::class cannot be used for compile-time class name resolution`)},
	{`$a::B`, always(`Dynamic class names are not allowed in compile-time class constant references`), always(`Dynamic class names are not allowed in compile-time class constant references`)},
	{expr: `self::B`},
	{`A::$b`, always(notConstant), always(notConstant)},
	{`$a->b`, always(notConstant), always(notConstant)},
	{`A::B->b`, []compileErrorFrom{{token.PHP80, token.PHP81, notConstant}}, []compileErrorFrom{{token.PHP80, token.PHP81, notConstant}}},
	{`E::B?->b`, []compileErrorFrom{{token.PHP80, token.PHP81, notConstant}}, []compileErrorFrom{{token.PHP80, token.PHP81, notConstant}}},
	{expr: `[1, "a" => 2]`},
	{`[$a]`, always(notConstant), always(notConstant)},
	{expr: `[...A::B]`},
	{`[1, ...f()]`, always(notConstant), always(notConstant)},
	{`[&$a]`, always(notConstant), always(notConstant)},
	{expr: `array(1)`},
	{expr: `1 + 2`},
	{`1 + $a`, always(notConstant), always(notConstant)},
	{expr: `-1`},
	{expr: `!true`},
	{expr: `~1`},
	{expr: `A ? B : C`},
	{expr: `A ?: $a`},
	{expr: `A ?? B`},
	{expr: `A[0]`},
	{expr: `A::B["x"]`},
	{expr: `[1][0]`},
	{`$a[0]`, always(notConstant), always(notConstant)},
	{`A[$a]`, always(notConstant), always(notConstant)},
	{`"a$b"`, always(notConstant), always(notConstant)},
	{expr: `"a" . B`},
	{expr: `__LINE__`},
	{`isset($a)`, always(notConstant), always(notConstant)},
	{`empty(1)`, always(notConstant), always(notConstant)},
	{`fn() => 1`, always(notConstant), always(notConstant)},
	{`static fn() => 1`, always(notConstant), always(notConstant)},
	{`function () {}`, []compileErrorFrom{{token.PHP74, token.PHP84, notConstant}, {token.PHP85, token.Latest, `Closures in constant expressions must be static`}}, []compileErrorFrom{{token.PHP74, token.PHP84, notConstant}, {token.PHP85, token.Latest, `Closures in constant expressions must be static`}}},
	{`static function () {}`, []compileErrorFrom{{token.PHP74, token.PHP84, notConstant}}, []compileErrorFrom{{token.PHP74, token.PHP84, notConstant}}},
	{`static function () use ($a) {}`, []compileErrorFrom{{token.PHP74, token.PHP84, notConstant}, {token.PHP85, token.Latest, `Cannot use(...) variables in constant expression`}}, []compileErrorFrom{{token.PHP74, token.PHP84, notConstant}, {token.PHP85, token.Latest, `Cannot use(...) variables in constant expression`}}},
	{`strlen(...)`, []compileErrorFrom{{token.PHP81, token.PHP84, notConstant}}, []compileErrorFrom{{token.PHP81, token.PHP84, notConstant}}},
	{`A::f(...)`, []compileErrorFrom{{token.PHP81, token.PHP84, notConstant}}, []compileErrorFrom{{token.PHP81, token.PHP84, notConstant}}},
	{`$a->f(...)`, since(token.PHP81, notConstant), since(token.PHP81, notConstant)},
	{`static::f(...)`, []compileErrorFrom{{token.PHP81, token.PHP84, notConstant}, {token.PHP85, token.Latest, `"static" is not allowed in compile-time constants`}}, []compileErrorFrom{{token.PHP81, token.PHP84, notConstant}, {token.PHP85, token.Latest, `"static" is not allowed in compile-time constants`}}},
	{`f(1)[0]`, always(notConstant), always(notConstant)},
	{`(int) "1"`, []compileErrorFrom{{token.PHP74, token.PHP84, notConstant}}, []compileErrorFrom{{token.PHP74, token.PHP84, notConstant}}},
	{`(int) $a`, always(notConstant), always(notConstant)},
	{`(string) 1`, []compileErrorFrom{{token.PHP74, token.PHP84, notConstant}}, []compileErrorFrom{{token.PHP74, token.PHP84, notConstant}}},
	{`(object) []`, []compileErrorFrom{{token.PHP74, token.PHP84, notConstant}}, []compileErrorFrom{{token.PHP74, token.PHP84, notConstant}, {token.PHP85, token.Latest, `Object casts are not supported in this context`}}},
	{`match(1) { default => 1 }`, since(token.PHP80, notConstant), since(token.PHP80, notConstant)},
	{`$a = 1`, always(notConstant), always(notConstant)},
	{`$a++`, always(notConstant), always(notConstant)},
	{`print 1`, always(notConstant), always(notConstant)},
	{`include "a"`, always(notConstant), always(notConstant)},
	{`exit`, always(notConstant), always(notConstant)},
	{`throw new B`, since(token.PHP80, notConstant), since(token.PHP80, notConstant)},
	{`yield 1`, always(notConstant), always(notConstant)},
	{`clone A`, always(notConstant), always(notConstant)},
	{`A instanceof B`, always(notConstant), always(notConstant)},
	{expr: `1 <=> 2`},
	{expr: `1 and 2`},
	{expr: `1 xor 2`},
	{`1 |> f(...)`, since(token.PHP85, notConstant), since(token.PHP85, notConstant)},
	{`@f()`, always(notConstant), always(notConstant)},
	{`@A`, always(notConstant), always(notConstant)},
	{`new B(f())`, always(notConstant), []compileErrorFrom{{token.PHP74, token.PHP80, notConstant}, {token.PHP81, token.Latest, newElsewhere}}},
	{`new B(...[1])`, []compileErrorFrom{{token.PHP74, token.PHP80, notConstant}, {token.PHP81, token.Latest, `Argument unpacking in constant expressions is not supported`}}, []compileErrorFrom{{token.PHP74, token.PHP80, notConstant}, {token.PHP81, token.Latest, newElsewhere}}},
	{`new B(x: 1)`, []compileErrorFrom{{token.PHP80, token.PHP80, notConstant}}, []compileErrorFrom{{token.PHP80, token.PHP80, notConstant}, {token.PHP81, token.Latest, newElsewhere}}},
	{
		`new (B)`, []compileErrorFrom{{token.PHP80, token.PHP80, notConstant}},
		[]compileErrorFrom{{token.PHP80, token.PHP80, notConstant}, {token.PHP81, token.Latest, newElsewhere}},
	},
	{`(new B)->x`, []compileErrorFrom{{token.PHP74, token.PHP81, notConstant}}, []compileErrorFrom{{token.PHP74, token.PHP81, notConstant}, {token.PHP82, token.Latest, newElsewhere}}},
	{`A::{$b}`, since(token.PHP83, notConstant), since(token.PHP83, notConstant)},
	{expr: `FOO`},
	{expr: `\N\FOO`},
	{expr: `namespace\FOO`},
	{expr: `true ? 1 : $a`},
	{expr: `false ? $a : 1`},
	{expr: `1 ?: $a`},
	{expr: `A ? 1 : $a`},
	{expr: `true || $a`},
	{expr: `false && f()`},
	{expr: `A && f()`},
	{expr: `true and $a`},
	{expr: `1 ?? $a`},
	{expr: `null ?? 1`},
	{`[$a][0]`, always(notConstant), always(notConstant)},
	{`[1, $a][0]`, always(notConstant), always(notConstant)},
	{expr: `[1][0] ?: f()`},
	{`"a" . $a`, always(notConstant), always(notConstant)},
	{`(array) 1`, []compileErrorFrom{{token.PHP74, token.PHP84, notConstant}}, []compileErrorFrom{{token.PHP74, token.PHP84, notConstant}}},
	{`(bool) 1`, []compileErrorFrom{{token.PHP74, token.PHP84, notConstant}}, []compileErrorFrom{{token.PHP74, token.PHP84, notConstant}}},
	{`(float) 1`, []compileErrorFrom{{token.PHP74, token.PHP84, notConstant}}, []compileErrorFrom{{token.PHP74, token.PHP84, notConstant}}},
	{`(object) ["a" => 1]`, []compileErrorFrom{{token.PHP74, token.PHP84, notConstant}}, []compileErrorFrom{{token.PHP74, token.PHP84, notConstant}, {token.PHP85, token.Latest, `Object casts are not supported in this context`}}},
	{`(object) A`, []compileErrorFrom{{token.PHP74, token.PHP84, notConstant}}, []compileErrorFrom{{token.PHP74, token.PHP84, notConstant}, {token.PHP85, token.Latest, `Object casts are not supported in this context`}}},
	{`+$a`, always(notConstant), always(notConstant)},
	{expr: `-A`},
	{`A::B->{"b"}`, []compileErrorFrom{{token.PHP80, token.PHP81, notConstant}}, []compileErrorFrom{{token.PHP80, token.PHP81, notConstant}}},
	{`A::B->{$b}`, since(token.PHP80, notConstant), since(token.PHP80, notConstant)},
	{`A::B->b->c`, []compileErrorFrom{{token.PHP80, token.PHP81, notConstant}}, []compileErrorFrom{{token.PHP80, token.PHP81, notConstant}}},
	{`A::B->b()`, since(token.PHP80, notConstant), since(token.PHP80, notConstant)},
	{expr: `A::{A::C}`},
	{`A::{f()}`, since(token.PHP83, notConstant), since(token.PHP83, notConstant)},
	{`[A::B => $a]`, always(notConstant), always(notConstant)},
	{`[$a => 1]`, always(notConstant), always(notConstant)},
	{`[new B]`, []compileErrorFrom{{token.PHP74, token.PHP80, notConstant}}, []compileErrorFrom{{token.PHP74, token.PHP80, notConstant}, {token.PHP81, token.Latest, newElsewhere}}},
	{`["x" => new B]`, []compileErrorFrom{{token.PHP74, token.PHP80, notConstant}}, []compileErrorFrom{{token.PHP74, token.PHP80, notConstant}, {token.PHP81, token.Latest, newElsewhere}}},
	{expr: `A ?: new B`},
	{`new B(new C)`, []compileErrorFrom{{token.PHP74, token.PHP80, notConstant}}, []compileErrorFrom{{token.PHP74, token.PHP80, notConstant}, {token.PHP81, token.Latest, newElsewhere}}},
	{`new B(x: $a)`, since(token.PHP80, notConstant), []compileErrorFrom{{token.PHP80, token.PHP80, notConstant}, {token.PHP81, token.Latest, newElsewhere}}},
	{`new B(new class {})`, []compileErrorFrom{{token.PHP74, token.PHP80, notConstant}, {token.PHP81, token.Latest, `Cannot use anonymous class in constant expression`}}, []compileErrorFrom{{token.PHP74, token.PHP80, notConstant}, {token.PHP81, token.Latest, newElsewhere}}},
	{`new B(...$a)`, []compileErrorFrom{{token.PHP74, token.PHP80, notConstant}, {token.PHP81, token.Latest, `Argument unpacking in constant expressions is not supported`}}, []compileErrorFrom{{token.PHP74, token.PHP80, notConstant}, {token.PHP81, token.Latest, newElsewhere}}},
	{`new B([$a, new C])`, always(notConstant), []compileErrorFrom{{token.PHP74, token.PHP80, notConstant}, {token.PHP81, token.Latest, newElsewhere}}},
	{`static fn($x) => $x`, always(notConstant), always(notConstant)},
	{`static function ($x = 1) { return $x; }`, []compileErrorFrom{{token.PHP74, token.PHP84, notConstant}}, []compileErrorFrom{{token.PHP74, token.PHP84, notConstant}}},
	{`static function () { return $this; }`, []compileErrorFrom{{token.PHP74, token.PHP84, notConstant}}, []compileErrorFrom{{token.PHP74, token.PHP84, notConstant}}},
	{`static function &() {}`, []compileErrorFrom{{token.PHP74, token.PHP84, notConstant}}, []compileErrorFrom{{token.PHP74, token.PHP84, notConstant}}},
	{`[static function () {}]`, []compileErrorFrom{{token.PHP74, token.PHP84, notConstant}}, []compileErrorFrom{{token.PHP74, token.PHP84, notConstant}}},
	{`[function () {}]`, []compileErrorFrom{{token.PHP74, token.PHP84, notConstant}, {token.PHP85, token.Latest, `Closures in constant expressions must be static`}}, []compileErrorFrom{{token.PHP74, token.PHP84, notConstant}, {token.PHP85, token.Latest, `Closures in constant expressions must be static`}}},
	{`new B(function () {})`, []compileErrorFrom{{token.PHP74, token.PHP84, notConstant}, {token.PHP85, token.Latest, `Closures in constant expressions must be static`}}, []compileErrorFrom{{token.PHP74, token.PHP80, notConstant}, {token.PHP81, token.Latest, newElsewhere}}},
	{`new B(static function () {})`, []compileErrorFrom{{token.PHP74, token.PHP84, notConstant}}, []compileErrorFrom{{token.PHP74, token.PHP80, notConstant}, {token.PHP81, token.Latest, newElsewhere}}},
	{`f(...)`, []compileErrorFrom{{token.PHP81, token.PHP84, notConstant}}, []compileErrorFrom{{token.PHP81, token.PHP84, notConstant}}},
	{expr: `f(1, ...)`},
	{`"f"(...)`, []compileErrorFrom{{token.PHP81, token.PHP84, notConstant}}, []compileErrorFrom{{token.PHP81, token.PHP84, notConstant}}},
	{`$f(...)`, []compileErrorFrom{{token.PHP81, token.PHP84, notConstant}, {token.PHP85, token.Latest, `Cannot use dynamic function name in constant expression`}}, []compileErrorFrom{{token.PHP81, token.PHP84, notConstant}, {token.PHP85, token.Latest, `Cannot use dynamic function name in constant expression`}}},
	{`new B()->f(...)`, since(token.PHP84, notConstant), since(token.PHP84, notConstant)},
	{`(new B)->f(...)`, since(token.PHP81, notConstant), since(token.PHP81, notConstant)},
	{`A::$b(...)`, []compileErrorFrom{{token.PHP81, token.PHP84, notConstant}, {token.PHP85, token.Latest, `Cannot use dynamic method name in constant expression`}}, []compileErrorFrom{{token.PHP81, token.PHP84, notConstant}, {token.PHP85, token.Latest, `Cannot use dynamic method name in constant expression`}}},
	{`self::f(...)`, []compileErrorFrom{{token.PHP81, token.PHP84, notConstant}}, []compileErrorFrom{{token.PHP81, token.PHP84, notConstant}}},
	{`A::{"f"}(...)`, []compileErrorFrom{{token.PHP81, token.PHP84, notConstant}}, []compileErrorFrom{{token.PHP81, token.PHP84, notConstant}}},
	{`[A::class, "f"](...)`, []compileErrorFrom{{token.PHP81, token.PHP84, notConstant}, {token.PHP85, token.Latest, `Cannot use dynamic function name in constant expression`}}, []compileErrorFrom{{token.PHP81, token.PHP84, notConstant}, {token.PHP85, token.Latest, `Cannot use dynamic function name in constant expression`}}},
	{`$x::f(...)`, []compileErrorFrom{{token.PHP81, token.PHP84, notConstant}, {token.PHP85, token.Latest, `Cannot use dynamic class name in constant expression`}}, []compileErrorFrom{{token.PHP81, token.PHP84, notConstant}, {token.PHP85, token.Latest, `Cannot use dynamic class name in constant expression`}}},
	{expr: `(A)`},
	{expr: `((1 + 2))`},
	{`(f())`, always(notConstant), always(notConstant)},
	{`(new B)`, []compileErrorFrom{{token.PHP74, token.PHP80, notConstant}}, []compileErrorFrom{{token.PHP74, token.PHP80, notConstant}, {token.PHP81, token.Latest, newElsewhere}}},
	{`"$a"`, always(notConstant), always(notConstant)},
	{`"a{$b}c"`, always(notConstant), always(notConstant)},
	{`$this`, always(notConstant), always(notConstant)},
	{`$this->x`, always(notConstant), always(notConstant)},
	{expr: `self::class`},
	{`STATIC::B`, always(`"static::" is not allowed in compile-time constants`), always(`"static::" is not allowed in compile-time constants`)},
	{`Static::Class`, always(`static::class cannot be used for compile-time class name resolution`), always(`static::class cannot be used for compile-time class name resolution`)},
	{expr: `A::CLASS`},
	{`f()::B`, always(`Dynamic class names are not allowed in compile-time class constant references`), always(`Dynamic class names are not allowed in compile-time class constant references`)},
	{expr: `"A"::B`},
	{`static::$b`, always(notConstant), always(notConstant)},
	{expr: `1 ? static::B : 1`},
	{`[static::class]`, always(`static::class cannot be used for compile-time class name resolution`), always(`static::class cannot be used for compile-time class name resolution`)},
}

func between(errors []compileErrorFrom, from, to token.Version) []compileErrorFrom {
	var in []compileErrorFrom
	for _, e := range errors {
		if e.from <= to && e.to >= from {
			in = append(in, compileErrorFrom{max(e.from, from), min(e.to, to), e.message})
		}
	}
	return in
}

func TestConstantExpressions(t *testing.T) {
	for _, tc := range constantExpressionCases {
		for _, place := range []struct {
			code string
			want []compileErrorFrom
		}{
			{`const X = %s;`, tc.value},
			{`function f($x = %s) {}`, tc.value},
			{`class C { function __construct(private $x = %s) {} }`, between(tc.value, token.PHP80, token.Latest)},
			{`function f() { static $x = %s; }`, between(tc.value, token.PHP74, token.PHP82)},
			{"#[A(%s)]\nclass C {}", between(tc.value, token.PHP80, token.Latest)},
			{"#[A(x: %s)]\nclass C {}", between(tc.value, token.PHP80, token.Latest)},
			{`class C { const X = %s; }`, tc.member},
			{`interface I { const X = %s; }`, tc.member},
			{`trait T { public $x = %s; }`, tc.member},
			{`new class { static $x = %s; };`, tc.member},
			{`enum E { const X = %s; }`, between(tc.member, token.PHP81, token.Latest)},
		} {
			code := strings.Replace(place.code, "%s", tc.expr, 1)
			t.Run(code, func(t *testing.T) { expectCompileErrors(t, code, place.want) })
		}
	}
}

func TestConstantExpressionPlaces(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want []compileErrorFrom
	}{
		{`const X = 1, Y = $a, Z = f();`, []compileErrorFrom{{token.PHP74, token.Latest, notConstant}, {token.PHP74, token.Latest, notConstant}}},
		{`class C { public $x = $a, $y = f(); }`, []compileErrorFrom{{token.PHP74, token.Latest, notConstant}, {token.PHP74, token.Latest, notConstant}}},
		{`function ($a = $b) {};`, always(notConstant)},
		{`fn($a = $b) => 1;`, always(notConstant)},
		{`class C { public $x = $a { get => $this->x; } }`, since(token.PHP84, notConstant)},
		{`static $a = $b;`, []compileErrorFrom{{token.PHP74, token.PHP82, notConstant}}},
		{`function f(#[A($a)] $x) {}`, since(token.PHP80, notConstant)},
		{`enum E { #[A(f())] case X; }`, since(token.PHP81, notConstant)},
		{"#[A(...[1])]\nfunction f() {}", since(token.PHP80, "Cannot use unpacking in attribute argument list")},
		{"#[A(...)]\nfunction f() {}", since(token.PHP81, "Cannot create Closure as attribute argument")},
		{"#[A(1, ...)]\nfunction f() {}", since(token.PHP86, "Cannot create Closure as attribute argument")},
		{`enum E: string { case X = f(); }`, []compileErrorFrom{{token.PHP81, token.PHP81, notInEnum}, {token.PHP82, token.Latest, notConstant}}},
		{`enum E: string { case X = new B; }`, []compileErrorFrom{{token.PHP81, token.PHP81, notInEnum}, {token.PHP82, token.Latest, newElsewhere}}},
		{`enum E { case X = $a; }`, []compileErrorFrom{{token.PHP81, token.PHP81, notInEnum}, {token.PHP82, token.Latest, "Case X of non-backed enum E must not have a value"}}},
		{`const X = static function ($y = f()) {};`, []compileErrorFrom{
			{token.PHP74, token.Latest, notConstant},
			{token.PHP74, token.PHP84, notConstant},
		}},
		{`const X = new B(...);`, []compileErrorFrom{{token.PHP81, token.PHP84, notConstant}, {token.PHP85, token.Latest, "Cannot create Closure for new expression"}}},
		{`class C { public $x = (object) [f()]; }`, []compileErrorFrom{{token.PHP74, token.PHP84, notConstant}, {token.PHP85, token.Latest, "Object casts are not supported in this context"}}},
		{`const X = $a::class;`, []compileErrorFrom{{token.PHP74, token.PHP74, "Cannot use ::class with dynamic class name"}, {token.PHP80, token.Latest, "(expression)::class cannot be used in constant expressions"}}},
		{"const X = `ls`;", always(notConstant)},
		{`define("X", f()); $x = $a; class C { public $x; function f($a, $b) { return $a; } }`, nil},
		{`class C { const X = static function () { return $a; }; }`, []compileErrorFrom{{token.PHP74, token.PHP84, notConstant}}},
	} {
		t.Run(tc.src, func(t *testing.T) { expectCompileErrors(t, tc.src, tc.want) })
	}
}

func TestConstantExpressionErrorsArePlacedOnTheCause(t *testing.T) {
	src := "<?php\nclass C {\n    const X = ['a', 1 + f()];\n    public $y = \"a{$b}\";\n}\n"
	got := (&CompileErrorRule{}).Check(parser.ParseFile(src, token.PHP84), src, nil)
	want := [][3]int{{2, 24, 27}, {3, 19, 21}}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i, f := range got {
		if at := [3]int{f.StartLine, f.StartCol, f.EndCol}; at != want[i] {
			t.Errorf("%q at %v, want %v", f.Message, at, want[i])
		}
	}
}
