package scope

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/textpos"
)

func TestWouldMerge(t *testing.T) {
	// Each source renames the variable at its first $old to $new.
	for _, c := range []struct {
		name, code string
		merges     bool
	}{
		{"a parameter", `function f($new) { $old = 1; return $old + $new; }`, true},
		{"a parameter nothing reads", `function f($new) { $old = 1; return $old; }`, true},
		{"two parameters", `function f($old, $new) {}`, true},
		{"two parameters of a method without a body", `interface I { function f($old, $new); }`, true},
		{"a local", `function f() { $old = 1; $new = 2; }`, true},
		{"a local written later in a branch", `function f($old) { if ($old) { $new = 2; } }`, true},
		{"a foreach variable", `function f($old) { foreach ($old as $new) {} }`, true},
		{"a caught exception", `function f($old) { try {} catch (E $new) {} }`, true},
		{"a destructured variable", `function f($old) { [$new] = $old; }`, true},
		{"a static variable", `function f($old) { static $new; }`, true},
		{"a global variable", `function f($old) { global $new; }`, true},
		{"top-level variables", `$old = 1; $new = 2;`, true},
		{"a property hook's implicit value", `class A { public int $p { set { $old = $new; } } }`, true},

		{"a variable only read", `function f($old) { return $new ?? $old; }`, true},
		{"a variable only read in a string", `function f($old) { return "$new"; }`, true},
		{"a variable a call may write", `function f($old) { preg_match('/a/', $old, $new); return $new; }`, true},
		{"a variable after a function on the same line", `function g(){}$new;$old = 1;`, true},

		{"a closure's capture", `function f($old, $x) { $g = function () use ($old, $new) { return $old; }; }`, true},
		{"a closure's parameter, renamed from outside", `function f($old) { return function ($new) use ($old) { return $old + $new; }; }`, true},
		{"a closure's local, renamed from outside", `function f($old) { return function () use ($old) { $new = $old; }; }`, true},
		{"an outer variable a closure captures from elsewhere", `function f($old) { return function () use ($new) { return $new; }; }`, true},
		{"a capture by reference", `function f($old) { return function () use (&$new) { $new = 1; }; }`, true},

		{"an arrow function's outer variable", `function f($new) { return fn($old) => $old + $new; }`, true},
		{"an outer variable read in two arrow functions", `function f($new) { return fn($old) => fn() => $old + $new; }`, true},
		{"an arrow function's parameter, renamed from outside", `function f($old) { return fn($new) => $old + $new; }`, true},
		{"an outer arrow function's parameter", `function f($old) { return fn($new) => fn() => $old; }`, true},
		{"an unset variable an arrow function reads", `function f($old) { return fn() => $new; }`, true},
		{"a variable an arrow function assigns", `function f($old) { return fn() => $new = $old; }`, true},

		{"nothing", `function f($old) { return $old; }`, false},
		{"another function's variable", `function f($old) {} function g($new) { return $new; }`, false},
		{"another method's variable", `class A { function f($old) {} function g($new) { return $new; } }`, false},
		{"a variable at the top of the file", `function f($old) {} $new = 1;`, false},
		{"a function's variable, from the top of the file", `function f($new) { return $new; } $old = 1;`, false},
		{"a nested function's variable", `function f($old) { function g($new) { return $new; } }`, false},
		{"an anonymous class's method's variable", `function f($old) { new class { function g($new) { return $new; } }; }`, false},
		{"a closure's variable, when it doesn't capture this one", `function f($old) { return function ($new) { return $new; }; }`, false},
		{"an outer variable the closure doesn't capture", `function f($new) { return function ($old) { return $old; }; }`, false},
		{"an arrow function's parameter, when it doesn't read this one", `function f($old) { return [fn($new) => $new, $old]; }`, false},
		{"an arrow function's assignment, when it doesn't read this one", `function f($old) { return [fn() => $new = 1, $old]; }`, false},
		{"an outer variable the arrow function doesn't read", `function f($new) { return [fn($old) => $old, $new]; }`, false},
		{"properties", `class A { public $new; static $n; function f($old) { return $this->new + self::$new + $old; } }`, false},
		{"text and comments", "function f($old) { /* $new */ return '$new' . $old; }", false},
		{"an import", `use App\new_; function f($old) {}`, false},
		{"a function under a file that has one of the two", `$old = 1; function f() { $new = 2; return $new; } echo $old;`, false},
		{"a read a function doesn't get from the file", `$new = 1; function f($old) { return $old + $new; }`, true},
		{"a function's read of a name only the file sets", `$old = 1; function f() { return $new; }`, false},
		{"a nested arrow function's parameter", `function f($old) { return [fn($a) => fn($new) => $new, $old]; }`, false},
		{"a nested arrow function that reads both", `function f($old) { return fn($a) => fn($new) => $new + $old; }`, true},
		{"a set hook's own $new and its $value", `class A { public int $p { set { $old = 1; $new = $value; } } }`, true},
	} {
		source := "<?php\n" + c.code
		doc := Collect(source)
		i := strings.Index(c.code, "$old")
		binding := doc.BindingAt(textpos.Position{Line: 1, Character: i + 1})
		if binding == nil {
			t.Fatalf("%s: $old has no binding", c.name)
		}
		if got := doc.WouldMerge(binding, "$new"); got != c.merges {
			t.Errorf("%s: WouldMerge = %v in %s", c.name, got, c.code)
		}
		if doc.WouldMerge(binding, "$old") || doc.WouldMerge(binding, "$unused") {
			t.Errorf("%s: its own name and an unused one merge nothing", c.name)
		}
	}
}

func TestUnboundVariables(t *testing.T) {
	doc := Collect("<?php\nfunction f($a) { $this->x = $a + $b; echo \"$c\"; }\n")
	var names []string
	for _, v := range doc.Unbound {
		names = append(names, v.Name)
	}
	if got := strings.Join(names, " "); got != "$b $c" {
		t.Errorf("unbound = %q, want the variables nothing in the file sets, without $this", got)
	}
}

func TestRenamingOntoAnImplicitHookValueMerges(t *testing.T) {
	for _, c := range []struct {
		code   string
		merges bool
	}{
		{`class A { public int $p { set { $old = 1; $this->p = $value; } } }`, true},
		{`class A { public int $p { set { $old = 1; $f = fn() => $value; } } }`, true},
		{`class A { public int $p { set => (fn($old) => $old + $value)(1); } }`, true},
		{`class A { public int $p { set(int $v) { $old = $v; } } }`, false},
		{`$old = 1; class A { public int $p { set => $value * 2; } }`, false},
	} {
		doc := Collect("<?php\n" + c.code)
		binding := doc.BindingAt(textpos.Position{Line: 1, Character: strings.Index(c.code, "$old") + 1})
		if binding == nil {
			t.Fatalf("$old has no binding in %s", c.code)
		}
		if got := doc.WouldMerge(binding, "$value"); got != c.merges {
			t.Errorf("WouldMerge = %v in %s", got, c.code)
		}
	}
}
