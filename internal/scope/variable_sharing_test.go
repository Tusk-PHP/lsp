package scope

import (
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// nthOf is the position of the nth (0-based) needle in a one-line source.
func nthOf(t *testing.T, source, needle string, n int) textpos.Position {
	t.Helper()
	from := 0
	for ; ; n-- {
		at := strings.Index(source[from:], needle)
		if at < 0 {
			t.Fatalf("too few %q in %q", needle, source)
		}
		if n == 0 {
			return textpos.Position{Character: from + at}
		}
		from += at + len(needle)
	}
}

// sharing returns which uses of name in a one-line source are the same
// variable as its nth one.
func sharing(t *testing.T, source, name string, n int) []int {
	t.Helper()
	doc := Collect(source)
	var at []textpos.Position
	for _, o := range doc.Occurrences(doc.BindingAt(nthOf(t, source, name, n))) {
		at = append(at, o.Range.Start)
	}
	var uses []int
	for i := range strings.Count(source, name) {
		if slices.Contains(at, nthOf(t, source, name, i)) {
			uses = append(uses, i)
		}
	}
	if len(uses) != len(at) {
		t.Errorf("%s: %d occurrences, %d of them spelled %s", source, len(at), len(uses), name)
	}
	return uses
}

func TestVariablesAreSharedOnlyWithArrowFunctions(t *testing.T) {
	for _, tt := range []struct {
		name, source, variable string
		of                     int
		want                   []int
	}{
		{"function", `<?php $x = 1; function f() { return $x; } echo $x;`, "$x", 0, []int{0, 2}},
		{"function's string", `<?php $x = 1; function f() { return "$x"; } echo "$x";`, "$x", 0, []int{0, 2}},
		{"method", `<?php $x = 1; class A { function f() { return $x; } }`, "$x", 0, []int{0}},
		{"property hook", `<?php $x = 1; class A { public $p { get => $x; } }`, "$x", 0, []int{0}},
		{"closure without use", `<?php function f($x) { return function () { return $x; }; }`, "$x", 0, []int{0}},
		{"closure with use", `<?php function f($x) { return function () use ($x) { return $x; }; }`, "$x", 0, []int{0, 1, 2}},
		{"anonymous class", `<?php function f($x) { return new class { function g() { return $x; } }; }`, "$x", 0, []int{0}},
		{"arrow function", `<?php function f($x) { return fn() => $x . "$x"; }`, "$x", 0, []int{0, 1, 2}},
		{"nested arrow functions", `<?php function f($x) { return fn() => fn() => $x; }`, "$x", 0, []int{0, 1}},
		{"string in nested arrow functions", `<?php function f($x) { return fn() => fn() => "$x"; }`, "$x", 0, []int{0, 1}},
		{"autoglobal", `<?php $_SESSION = []; function f() { return $_SESSION; }`, "$_SESSION", 0, []int{0, 1}},
		{"autoglobal nothing writes", `<?php function f() { return $_GET; }`, "$_GET", 0, nil},

		{"nested parameter", `<?php function g(){ $b = 1; return [fn($a) => fn($b) => $b, $b]; }`, "$b", 0, []int{0, 3}},
		{"nested parameter itself", `<?php function g(){ $b = 1; return [fn($a) => fn($b) => $b, $b]; }`, "$b", 1, []int{1, 2}},
		{"nested by-reference return", `<?php function g($b){ return fn() => fn &($b) => $b; }`, "$b", 0, []int{0}},
		{"past a nested arrow function", `<?php function g($b){ return fn() => [fn($b) => $b, $b]; }`, "$b", 0, []int{0, 3}},
		{"nested in a nested one", `<?php function g($b){ return fn() => fn($b) => fn($c) => $b; }`, "$b", 0, []int{0}},
		{"closure in an arrow function", `<?php function g($b){ return fn() => function () { return $b; }; }`, "$b", 0, []int{0}},
		{"closure's parameter", `<?php function g($b){ return fn() => [function ($b): int { return $b; }, $b]; }`, "$b", 0, []int{0, 3}},
		{"closure using it", `<?php function g($b){ return fn() => function () use ($b) { return $b; }; }`, "$b", 0, []int{0, 1, 2}},
		{"anonymous class in an arrow function", `<?php function g($b){ return fn() => new class($b) { public $b; function h($b) { return $b; } }; }`, "$b", 0, []int{0, 1}},
		{"static property", `<?php function g($b){ return fn() => self::$b + $b; }`, "$b", 0, []int{0, 2}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := sharing(t, tt.source, tt.variable, tt.of); !slices.Equal(got, tt.want) {
				t.Errorf("%s\nuses of %s that are its number %d: %v, want %v", tt.source, tt.variable, tt.of, got, tt.want)
			}
		})
	}
}

// Code being typed: a function nested in an arrow function that isn't
// finished captures nothing past where it breaks off, and the outer variable
// keeps the uses before it.
func TestUnfinishedFunctionInArrowFunction(t *testing.T) {
	for _, source := range []string{
		`<?php function g($b){ return fn() => [$b, fn(`,
		`<?php function g($b){ return fn() => [$b, fn`,
		`<?php function g($b){ return fn() => [$b, fn()`,
		`<?php function g($b){ return fn() => [$b, fn() =>`,
		`<?php function g($b){ return fn() => [$b, function () use (`,
		`<?php function g($b){ return fn() => [$b, function () {`,
		`<?php function g($b){ return fn() => [$b, new class {`,
	} {
		if got := sharing(t, source, "$b", 0); !slices.Equal(got, []int{0, 1}) {
			t.Errorf("%s: uses %v, want both", source, got)
		}
	}
}

func TestSetHooksImplicitValueHasNoDeclarationInTheSource(t *testing.T) {
	source := `<?php class A { public int $p { set => $value * 2 + $value; } }`
	doc := Collect(source)
	value := doc.BindingAt(nthOf(t, source, "$value", 0))
	if value == nil || value.Kind != BindingParameter || !value.Implicit {
		t.Fatalf("$value = %+v, want an implicit parameter", value)
	}
	if got := sharing(t, source, "$value", 1); !slices.Equal(got, []int{0, 1}) {
		t.Errorf("uses of $value: %v, want the two reads", got)
	}
	if b := doc.BindingAt(nthOf(t, source, "set", 0)); b != nil {
		t.Errorf("the set keyword is %+v, want no variable", b)
	}

	explicit := `<?php class A { public int $p { set(int $value) => $value * 2; } }`
	if got := sharing(t, explicit, "$value", 0); !slices.Equal(got, []int{0, 1}) {
		t.Errorf("uses of the written $value: %v, want both", got)
	}
	if b := Collect(explicit).BindingAt(nthOf(t, explicit, "$value", 0)); b.Implicit {
		t.Error("a written $value is implicit")
	}
}
