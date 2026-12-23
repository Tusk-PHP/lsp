package checks

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/rule"
	"github.com/Tusk-PHP/parser/token"
)

// The messages are PHP's own, from php -l on 7.4 to 8.6. Three things differ
// on purpose: a union is shown as written, where PHP sorts it; an anonymous
// class is class@anonymous, without the path PHP adds; and void $x = null
// isn't described as the ?void PHP 8 makes of it.
var typeCompileErrorCases = []struct {
	src  string
	want []compileErrorFrom
}{
	{`class A { public readonly $x; }`, since(token.PHP81, `Readonly property A::$x must have type`)},
	{`class A { public readonly $x, $y; }`, since(token.PHP81, `Readonly property A::$x must have type`)},
	{`class A { public static readonly int $x; }`, since(token.PHP81, `Static property A::$x cannot be readonly`)},
	{`class A { public static readonly $x; }`, since(token.PHP81, `Readonly property A::$x must have type`)},
	{`class A { public readonly int $x = 1; }`, []compileErrorFrom{{token.PHP81, token.PHP85, `Readonly property A::$x cannot have default value`}}},
	{`class A { public readonly $x = 1; }`, since(token.PHP81, `Readonly property A::$x must have type`)},
	{`readonly class A { public $x; }`, since(token.PHP82, `Readonly property A::$x must have type`)},
	{`readonly class A { public static int $x; }`, since(token.PHP82, `Static property A::$x cannot be readonly`)},
	{`readonly class A { public static $x; }`, since(token.PHP82, `Readonly property A::$x must have type`)},
	{`readonly class A { public int $x = 1; }`, []compileErrorFrom{{token.PHP82, token.PHP85, `Readonly property A::$x cannot have default value`}}},
	{`readonly class A { function __construct(public $x) {} }`, since(token.PHP82, `Readonly property A::$x must have type`)},
	{`new readonly class { public $x; };`, since(token.PHP83, `Readonly property class@anonymous::$x must have type`)},
	{`new class { public readonly $x; };`, since(token.PHP81, `Readonly property class@anonymous::$x must have type`)},
	{`new class { public static readonly int $x; };`, since(token.PHP81, `Static property class@anonymous::$x cannot be readonly`)},
	{`new class { public readonly int $x = 1; };`, []compileErrorFrom{{token.PHP81, token.PHP85, `Readonly property class@anonymous::$x cannot have default value`}}},
	{`trait A { public readonly $x; }`, since(token.PHP81, `Readonly property A::$x must have type`)},
	{`class A { function __construct(public readonly $x) {} }`, since(token.PHP81, `Readonly property A::$x must have type`)},
	{`class A { function __construct(readonly $x) {} }`, since(token.PHP81, `Readonly property A::$x must have type`)},
	{`class A { public readonly int $x { get => 1; } }`, since(token.PHP84, `Hooked properties cannot be readonly`)},
	{`readonly class A { public int $x { get => 1; } }`, since(token.PHP84, `Hooked properties cannot be readonly`)},
	{`class A { public readonly $x { get => 1; } }`, since(token.PHP84, `Readonly property A::$x must have type`)},
	{`class A { function __construct(public readonly int $x { get => 1; }) {} }`, since(token.PHP84, `Hooked properties cannot be readonly`)},
	{`readonly class A { function __construct(public int $x { get => 1; }) {} }`, since(token.PHP84, `Hooked properties cannot be readonly`)},
	{`interface A { public readonly int $x { get; } }`, since(token.PHP84, `Hooked properties cannot be readonly`)},
	{`class A { public static readonly int $x { get => 1; } }`, since(token.PHP84, `Static property A::$x cannot be readonly`)},
	{`class A { public private(set) $x; }`, since(token.PHP84, `Property with asymmetric visibility A::$x must have type`)},
	{`class A { private(set) $x; }`, since(token.PHP84, `Property with asymmetric visibility A::$x must have type`)},
	{`class A { public(set) $x; }`, since(token.PHP84, `Property with asymmetric visibility A::$x must have type`)},
	{`class A { static private(set) $x; }`, []compileErrorFrom{{token.PHP84, token.PHP84, `Static property may not have asymmetric visibility`}, {token.PHP85, token.Latest, `Property with asymmetric visibility A::$x must have type`}}},
	{`class A { static private(set) int $x; }`, []compileErrorFrom{{token.PHP84, token.PHP84, `Static property may not have asymmetric visibility`}}},
	{`class A { public private(set) static int $x; }`, []compileErrorFrom{{token.PHP84, token.PHP84, `Static property may not have asymmetric visibility`}}},
	{`class A { private public(set) int $x; }`, since(token.PHP84, `Visibility of property A::$x must not be weaker than set visibility`)},
	{`class A { protected public(set) int $x; }`, since(token.PHP84, `Visibility of property A::$x must not be weaker than set visibility`)},
	{`class A { private protected(set) int $x; }`, since(token.PHP84, `Visibility of property A::$x must not be weaker than set visibility`)},
	{`class A { private public(set) $x; }`, since(token.PHP84, `Property with asymmetric visibility A::$x must have type`)},
	{`class A { public private(set) readonly $x; }`, since(token.PHP84, `Readonly property A::$x must have type`)},
	{`class A { private public(set) readonly int $x; }`, since(token.PHP84, `Visibility of property A::$x must not be weaker than set visibility`)},
	{`class A { function __construct(public(set) $x) {} }`, since(token.PHP84, `Property with asymmetric visibility A::$x must have type`)},
	{`class A { function __construct(private(set) $x) {} }`, since(token.PHP84, `Property with asymmetric visibility A::$x must have type`)},
	{`class A { function __construct(private public(set) int $x) {} }`, since(token.PHP84, `Visibility of property A::$x must not be weaker than set visibility`)},
	{`class A { function __construct(protected public(set) $x) {} }`, since(token.PHP84, `Property with asymmetric visibility A::$x must have type`)},
	{`new class { private public(set) int $x; };`, since(token.PHP84, `Visibility of property class@anonymous::$x must not be weaker than set visibility`)},
	{`new class { private(set) $x; };`, since(token.PHP84, `Property with asymmetric visibility class@anonymous::$x must have type`)},
	{`class A { public private(set) $x { get => 1; } }`, since(token.PHP84, `Property with asymmetric visibility A::$x must have type`)},
	{`interface I { public private(set) $x { get; } }`, since(token.PHP84, `Property with asymmetric visibility I::$x must have type`)},
	{`class A { public callable $x; }`, always(`Property A::$x cannot have type callable`)},
	{`class A { public ?callable $x; }`, []compileErrorFrom{{token.PHP74, token.PHP74, `Property A::$x cannot have type callable`}, {token.PHP80, token.Latest, `Property A::$x cannot have type ?callable`}}},
	{`class A { public int|callable $x; }`, since(token.PHP80, `Property A::$x cannot have type int|callable`)},
	{`class A { public callable|int|null $x; }`, since(token.PHP80, `Property A::$x cannot have type callable|int|null`)},
	{`class A { public CALLABLE $x; }`, always(`Property A::$x cannot have type callable`)},
	{`class A { public void $x; }`, always(`Property A::$x cannot have type void`)},
	{`class A { public ?void $x; }`, []compileErrorFrom{{token.PHP74, token.PHP74, `Property A::$x cannot have type void`}, {token.PHP80, token.Latest, `Void can only be used as a standalone type`}}},
	{`class A { public int|void $x; }`, since(token.PHP80, `Void can only be used as a standalone type`)},
	{`class A { public never $x; }`, since(token.PHP81, `Property A::$x cannot have type never`)},
	{`class A { public ?never $x; }`, since(token.PHP81, `never can only be used as a standalone type`)},
	{`class A { public ?mixed $x; }`, since(token.PHP80, `Type mixed cannot be marked as nullable since mixed already includes null`)},
	{`class A { public int|mixed $x; }`, since(token.PHP80, `Type mixed can only be used as a standalone type`)},
	{`class A { public static callable $x; }`, always(`Property A::$x cannot have type callable`)},
	{`class A { public void $x, $y; }`, always(`Property A::$x cannot have type void`)},
	{`class A { public readonly callable $x; }`, since(token.PHP81, `Property A::$x cannot have type callable`)},
	{`class A { public private(set) void $x; }`, since(token.PHP84, `Property A::$x cannot have type void`)},
	{`class A { public callable $x { get => 1; } }`, since(token.PHP84, `Property A::$x cannot have type callable`)},
	{`new class { public callable $x; };`, always(`Property class@anonymous::$x cannot have type callable`)},
	{`trait T { public void $x; }`, always(`Property T::$x cannot have type void`)},
	{`class A { function __construct(public callable $x) {} }`, since(token.PHP80, `Property A::$x cannot have type callable`)},
	{`class A { function __construct(public ?callable $x) {} }`, since(token.PHP80, `Property A::$x cannot have type ?callable`)},
	{`class A { function __construct(public void $x) {} }`, since(token.PHP80, `void cannot be used as a parameter type`)},
	{`class A { function __construct(public never $x) {} }`, since(token.PHP81, `never cannot be used as a parameter type`)},
	{`class A { function __construct(public readonly callable $x) {} }`, since(token.PHP81, `Property A::$x cannot have type callable`)},
	{`class A { const void X = 1; }`, since(token.PHP83, `Class constant A::X cannot have type void`)},
	{`class A { const never X = 1; }`, since(token.PHP83, `Class constant A::X cannot have type never`)},
	{`class A { const callable X = 1; }`, since(token.PHP83, `Class constant A::X cannot have type callable`)},
	{`class A { const ?callable X = null; }`, since(token.PHP83, `Class constant A::X cannot have type ?callable`)},
	{`class A { const callable|int X = 1; }`, since(token.PHP83, `Class constant A::X cannot have type callable|int`)},
	{`interface I { const void X = 1, Y = 2; }`, since(token.PHP83, `Class constant I::X cannot have type void`)},
	{`new class { const callable X = 1; };`, since(token.PHP83, `Class constant class@anonymous::X cannot have type callable`)},
	{`class A { const ?mixed X = 1; }`, since(token.PHP83, `Type mixed cannot be marked as nullable since mixed already includes null`)},
	{`function f(void $a) {}`, always(`void cannot be used as a parameter type`)},
	{`function f(void ...$a) {}`, always(`void cannot be used as a parameter type`)},
	{`function f(VOID $a) {}`, always(`void cannot be used as a parameter type`)},
	{`function f(never $x) {}`, since(token.PHP81, `never cannot be used as a parameter type`)},
	{`function f(never $x = 1) {}`, since(token.PHP81, `never cannot be used as a parameter type`)},
	{`fn(void $a) => 1;`, always(`void cannot be used as a parameter type`)},
	{`function (void $a) {};`, always(`void cannot be used as a parameter type`)},
	{`class A { function f(void $a) {} }`, always(`void cannot be used as a parameter type`)},
	{`interface I { function f(never $a); }`, since(token.PHP81, `never cannot be used as a parameter type`)},
	{`function f(?void $a) {}`, []compileErrorFrom{{token.PHP74, token.PHP74, `void cannot be used as a parameter type`}, {token.PHP80, token.Latest, `Void can only be used as a standalone type`}}},
	{`function f(void|int $a) {}`, since(token.PHP80, `Void can only be used as a standalone type`)},
	{`function f(): ?void {}`, []compileErrorFrom{{token.PHP74, token.PHP74, `Void type cannot be nullable`}, {token.PHP80, token.Latest, `Void can only be used as a standalone type`}}},
	{`function f(): void|int {}`, since(token.PHP80, `Void can only be used as a standalone type`)},
	{`function f(): int|void {}`, since(token.PHP80, `Void can only be used as a standalone type`)},
	{`function f(): void|null {}`, since(token.PHP80, `Void can only be used as a standalone type`)},
	{`function f(): void|never {}`, since(token.PHP80, `Void can only be used as a standalone type`)},
	{`function f(): never|void {}`, since(token.PHP80, `Void can only be used as a standalone type`)},
	{`function f(): ?never {}`, since(token.PHP81, `never can only be used as a standalone type`)},
	{`function f(): int|never {}`, since(token.PHP81, `never can only be used as a standalone type`)},
	{`function f(): never|null {}`, since(token.PHP81, `never can only be used as a standalone type`)},
	{`function f(?never $x) {}`, since(token.PHP81, `never can only be used as a standalone type`)},
	{`function f(): (A&B)|never {}`, since(token.PHP82, `never can only be used as a standalone type`)},
	{`function f(): (A&B)|void {}`, since(token.PHP82, `Void can only be used as a standalone type`)},
	{`function f(): (A&B)|mixed {}`, since(token.PHP82, `Type mixed can only be used as a standalone type`)},
	{`function f(?mixed $x) {}`, since(token.PHP80, `Type mixed cannot be marked as nullable since mixed already includes null`)},
	{`function f(): ?mixed {}`, since(token.PHP80, `Type mixed cannot be marked as nullable since mixed already includes null`)},
	{`function f(int|mixed $x) {}`, since(token.PHP80, `Type mixed can only be used as a standalone type`)},
	{`function f(mixed|int $x) {}`, since(token.PHP80, `Type mixed can only be used as a standalone type`)},
	{`function f(mixed|null $x) {}`, since(token.PHP80, `Type mixed can only be used as a standalone type`)},
	{`function f(mixed|void $x) {}`, since(token.PHP80, `Type mixed can only be used as a standalone type`)},
	{`function f(void|mixed $x) {}`, since(token.PHP80, `Type mixed can only be used as a standalone type`)},
	{`function f(mixed|never $x) {}`, since(token.PHP80, `Type mixed can only be used as a standalone type`)},
	{`function f(mixed|mixed $x) {}`, since(token.PHP80, `Type mixed can only be used as a standalone type`)},
	{`function f(void $x = null) {}`, always(`void cannot be used as a parameter type`)},
	{`$f = fn(): ?void => 1;`, []compileErrorFrom{{token.PHP74, token.PHP74, `Void type cannot be nullable`}, {token.PHP80, token.Latest, `Void can only be used as a standalone type`}}},
	{`$f = function (): int|never {};`, since(token.PHP81, `never can only be used as a standalone type`)},
	{`function f(): static {}`, since(token.PHP80, `Cannot use "static" when no class scope is active`)},
	{`function f(): self {}`, always(`Cannot use "self" when no class scope is active`)},
	{`function f(): parent {}`, always(`Cannot use "parent" when no class scope is active`)},
	{`function f(self $x) {}`, always(`Cannot use "self" when no class scope is active`)},
	{`function f(SELF $x) {}`, always(`Cannot use "self" when no class scope is active`)},
	{`function f(parent $x) {}`, always(`Cannot use "parent" when no class scope is active`)},
	{`function f(?self $x) {}`, always(`Cannot use "self" when no class scope is active`)},
	{`function f(): self|int {}`, since(token.PHP80, `Cannot use "self" when no class scope is active`)},
	{`function f(): A|self|null {}`, since(token.PHP80, `Cannot use "self" when no class scope is active`)},
	{`function f(): int|static {}`, since(token.PHP80, `Cannot use "static" when no class scope is active`)},
	{`function f(): self&A {}`, since(token.PHP81, `Cannot use "self" when no class scope is active`)},
	{`function f(): (self&A)|null {}`, since(token.PHP82, `Cannot use "self" when no class scope is active`)},
	{`class A { function g() { function f(): static {} } }`, since(token.PHP80, `Cannot use "static" when no class scope is active`)},
	{`class A { function g() { function f(self $x) {} } }`, always(`Cannot use "self" when no class scope is active`)},
	{`class A { function g(parent $x) {} }`, since(token.PHP80, `Cannot use "parent" when current class scope has no parent`)},
	{`class A { function g(): parent {} }`, since(token.PHP80, `Cannot use "parent" when current class scope has no parent`)},
	{`class A { public parent $x; }`, since(token.PHP80, `Cannot use "parent" when current class scope has no parent`)},
	{`interface I { function g(parent $x); }`, since(token.PHP80, `Cannot use "parent" when current class scope has no parent`)},
	{`enum E { function g(parent $x) {} }`, since(token.PHP81, `Cannot use "parent" when current class scope has no parent`)},
	{`new class { function g(parent $x) {} };`, since(token.PHP80, `Cannot use "parent" when current class scope has no parent`)},
	{`namespace N; function f(self $x) {}`, always(`Cannot use "self" when no class scope is active`)},
	{`function f(): static { return; }`, since(token.PHP80, `Cannot use "static" when no class scope is active`)},
	{`function f(): self { return; }`, always(`Cannot use "self" when no class scope is active`)},
	{`function f(): ?void { return 1; }`, []compileErrorFrom{{token.PHP74, token.PHP74, `Void type cannot be nullable`}, {token.PHP80, token.Latest, `Void can only be used as a standalone type`}}},
	{`class A { function f(): ?void { return; } }`, []compileErrorFrom{{token.PHP74, token.PHP74, `Void type cannot be nullable`}, {token.PHP80, token.Latest, `Void can only be used as a standalone type`}}},
	{`function f(): int|void { return; }`, since(token.PHP80, `Void can only be used as a standalone type`)},
	{`function f(): int|never { return; }`, []compileErrorFrom{{token.PHP80, token.PHP80, `A function with return type must return a value`}, {token.PHP81, token.Latest, `never can only be used as a standalone type`}}},
	{`interface I { public callable $x { get; } }`, since(token.PHP84, `Property I::$x cannot have type callable`)},
	{`enum E { const callable X = 1; }`, since(token.PHP83, `Class constant E::X cannot have type callable`)},
	{`trait T { const never X = 1; }`, since(token.PHP83, `Class constant T::X cannot have type never`)},
	{`class A { const parent X = 1; }`, since(token.PHP83, `Cannot use "parent" when current class scope has no parent`)},
	{`class A { function __construct(public parent $x) {} }`, since(token.PHP80, `Cannot use "parent" when current class scope has no parent`)},
	{`interface I extends J { function g(parent $x); }`, since(token.PHP80, `Cannot use "parent" when current class scope has no parent`)},
	{`class A { function g(): ?parent { return null; } }`, since(token.PHP80, `Cannot use "parent" when current class scope has no parent`)},
	{`class A { public int $x { set(void $v) {} } }`, since(token.PHP84, `void cannot be used as a parameter type`)},
	{`class A { public int $x { set(?mixed $v) {} } }`, since(token.PHP84, `Type mixed cannot be marked as nullable since mixed already includes null`)},
	{`class A { public int $x { set(parent $v) {} } }`, since(token.PHP84, `Cannot use "parent" when current class scope has no parent`)},
	{`class A { public static private(set) callable $x; }`, []compileErrorFrom{{token.PHP84, token.PHP84, `Static property may not have asymmetric visibility`}, {token.PHP85, token.Latest, `Property A::$x cannot have type callable`}}},
	{`class A { public static readonly callable $x; }`, since(token.PHP81, `Property A::$x cannot have type callable`)},
	{`class A { public private(set) $x = 1; }`, since(token.PHP84, `Property with asymmetric visibility A::$x must have type`)},
	{`class A { function __construct(public ?void $x) {} }`, since(token.PHP80, `Void can only be used as a standalone type`)},
	{`class A { function __construct(public ?never $x) {} }`, since(token.PHP81, `never can only be used as a standalone type`)},
	{`class A { function __construct(public int|callable $x) {} }`, since(token.PHP80, `Property A::$x cannot have type int|callable`)},
	{`class A { public readonly int $x, $y = 1; }`, []compileErrorFrom{{token.PHP81, token.PHP85, `Readonly property A::$y cannot have default value`}}},
	{`class A { function f(): ?never { return; } }`, []compileErrorFrom{{token.PHP74, token.PHP80, `A function with return type must return a value (did you mean "return null;" instead of "return;"?)`}, {token.PHP81, token.Latest, `never can only be used as a standalone type`}}},
	{`function f(): ?never { return; }`, []compileErrorFrom{{token.PHP74, token.PHP80, `A function with return type must return a value (did you mean "return null;" instead of "return;"?)`}, {token.PHP81, token.Latest, `never can only be used as a standalone type`}}},
	{`function f(): void|int { return; }`, since(token.PHP80, `Void can only be used as a standalone type`)},
	{`function f(): ?mixed { return; }`, []compileErrorFrom{{token.PHP74, token.PHP74, `A function with return type must return a value (did you mean "return null;" instead of "return;"?)`}, {token.PHP80, token.Latest, `Type mixed cannot be marked as nullable since mixed already includes null`}}},
	{`function f(): int|mixed { return; }`, since(token.PHP80, `Type mixed can only be used as a standalone type`)},
	{`function f(): ?void { yield 1; }`, []compileErrorFrom{{token.PHP74, token.PHP74, `Void type cannot be nullable`}, {token.PHP80, token.Latest, `Void can only be used as a standalone type`}}},
	{`abstract class A { abstract public callable $x { get; } }`, since(token.PHP84, `Property A::$x cannot have type callable`)},
	{`class A { private(set) static $x; }`, []compileErrorFrom{{token.PHP84, token.PHP84, `Static property may not have asymmetric visibility`}, {token.PHP85, token.Latest, `Property with asymmetric visibility A::$x must have type`}}},
	{`namespace N; class A { public readonly $x; }`, since(token.PHP81, `Readonly property N\A::$x must have type`)},

	// PHP compiles these.
	{`class A { public readonly int $x, $y; }`, nil},
	{`readonly class A { public int $x; public function __construct(public string $y = "a") {} }`, nil},
	{`class A { function __construct(public readonly int $x = 1) {} }`, nil},
	{`class A { protected protected(set) int $x; private private(set) int $y; public public(set) int $z; }`, nil},
	{`class A { public private(set) readonly int $x; }`, nil},
	{`class A { function __construct(private(set) int $x) {} }`, nil},
	{`class A { public private(set) int $x { get => 1; set => 1; } }`, nil},
	{`interface I { public private(set) int $x { get; set; } }`, nil},
	{`class A { public mixed $x; }`, nil},
	{`class A { const int X = 1; const mixed Y = 1; }`, nil},
	{`function f(): void {}`, nil},
	{`function f(): never {}`, nil},
	{`function f(): (A&B)|null {}`, nil},
	{`function f(): mixed {}`, nil},
	{`function f(mixed $x = null) {}`, nil},
	{`function (): static {};`, nil},
	{`function (self $x): parent {};`, nil},
	{`fn(self $x): static => 1;`, nil},
	{`static fn(self $x): static => 1;`, nil},
	{`static function (self $x): static {};`, nil},
	{`function f() { return fn(self $x): static => 1; }`, nil},
	{`function f() { return function (self $x): parent {}; }`, nil},
	{`class A { function g() { return fn(self $x): static => 1; } }`, nil},
	{`class A { function g(self $x): static {} }`, nil},
	{`class A extends B { function g(parent $x): parent {} }`, nil},
	{`interface I { function g(self $x): static; }`, nil},
	{`trait T { function g(self $x): parent {} }`, nil},
	{`enum E { function g(self $x): static {} }`, nil},
	{`new class { function g(self $x): static {} };`, nil},
	{`class A { function g() { return function (parent $x) {}; } }`, nil},
	{`trait T { public parent $x; }`, nil},
	{`new class extends B { function g(parent $x) {} };`, nil},
	{`function f(A|B $x, ?C $y, int|null $z): A|null {}`, nil},
	{`class A { public int|null $x; public ?B $y; public self $z; public static ?self $i; }`, nil},
	{`class A { static function f(): static { return new static; } }`, nil},
	{`class A { function f(callable $x, ?callable $y = null): callable { return $x; } }`, nil},
}

func TestCompileErrorsInTypesAndProperties(t *testing.T) {
	for _, tc := range typeCompileErrorCases {
		t.Run(tc.src, func(t *testing.T) { expectCompileErrors(t, tc.src, tc.want) })
	}
}

func TestEachRefusedTypeIsReported(t *testing.T) {
	expectCompileErrors(t, `function f(self $x, void $y): ?mixed {}`, []compileErrorFrom{
		{token.PHP74, token.Latest, "void cannot be used as a parameter type"},
		{token.PHP74, token.Latest, `Cannot use "self" when no class scope is active`},
		{token.PHP80, token.Latest, "Type mixed cannot be marked as nullable since mixed already includes null"},
	})
}

// PHP refuses these for another reason, which a finding about the type or the
// property would hide.
func TestTypeAndPropertyErrorsLeaveOtherErrorsAlone(t *testing.T) {
	for _, src := range []string{
		`interface I { public readonly $x; }`,
		`class A { function f(public readonly $x) {} }`,
		`abstract class A { abstract function __construct(public readonly $x); }`,
		`interface I { function __construct(public callable $x); }`,
		`function f(\void $x): \self {}`,
	} {
		t.Run(src, func(t *testing.T) { expectCompileErrors(t, src, nil) })
	}
}

func TestTypeErrorsArePlacedOnTheType(t *testing.T) {
	src := "<?php\nclass A {\n    public ?callable $a;\n    public readonly $b;\n    function f(int|mixed $c): parent {}\n}\n"
	got := (&CompileErrorRule{}).Check(parser.ParseFile(src, token.PHP83), src, nil)
	want := map[string][3]int{
		"Property A::$a cannot have type ?callable":                  {2, 11, 20},
		"Readonly property A::$b must have type":                     {3, 20, 22},
		"Type mixed can only be used as a standalone type":           {4, 15, 24},
		`Cannot use "parent" when current class scope has no parent`: {4, 30, 36},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for _, f := range got {
		if at := [3]int{f.StartLine, f.StartCol, f.EndCol}; at != want[f.Message] {
			t.Errorf("%q at %v, want %v", f.Message, at, want[f.Message])
		}
	}
}

func TestMixedInAUnionIsReportedOnce(t *testing.T) {
	for _, typ := range []string{"int|mixed", "mixed|null", "?mixed"} {
		src := "<?php\nfunction f(" + typ + " $x) {}\n"
		file := parser.ParseFile(src, token.PHP83)
		got := append((&CompileErrorRule{}).Check(file, src, nil), (&RedundantUnionRule{}).Check(file, src, nil)...)
		if len(got) != 1 || got[0].Code != rule.CompileError {
			t.Errorf("%s: got %+v, want one compile error", typ, got)
		}
	}
}
