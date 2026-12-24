package checks

import (
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/rule"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/token"
)

// ---- UndefinedVariableRule tests ----

func TestUndefinedVariableRule(t *testing.T) {
	checker := &UndefinedVariableRule{}

	t.Run("simple defined variable is not flagged", func(t *testing.T) {
		source := `<?php
function run() {
    $x = 1;
    echo $x;
}
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertNoFindings(t, findings)
	})

	t.Run("undefined read is flagged", func(t *testing.T) {
		source := `<?php
function run() {
    echo $undefined;
}
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertFindingCodes(t, findings, []string{"undefined-variable"})
	})

	t.Run("parameter is not flagged", func(t *testing.T) {
		source := `<?php
function run($param) {
    echo $param;
}
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertNoFindings(t, findings)
	})

	t.Run("superglobals are not flagged", func(t *testing.T) {
		source := `<?php
function run() {
    $a = $_GET['id'];
    $b = $_POST['name'];
    $c = $_SERVER['HTTP_HOST'];
    $d = $_SESSION['user'];
    $e = $_COOKIE['token'];
    $f = $_FILES['upload'];
    $g = $_ENV['APP_KEY'];
    $h = $_REQUEST['data'];
    $i = $GLOBALS['foo'];
}
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertNoFindings(t, findings)
	})

	t.Run("$this is not flagged", func(t *testing.T) {
		source := `<?php
class Foo {
    private $bar = 1;
    public function run() {
        return $this->bar;
    }
}
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertNoFindings(t, findings)
	})

	t.Run("foreach value binding is not flagged", func(t *testing.T) {
		source := `<?php
function run(array $items) {
    foreach ($items as $item) {
        echo $item;
    }
}
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertNoFindings(t, findings)
	})

	t.Run("foreach key binding is not flagged", func(t *testing.T) {
		source := `<?php
function run(array $items) {
    foreach ($items as $key => $value) {
        echo $key . ': ' . $value;
    }
}
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertNoFindings(t, findings)
	})

	t.Run("catch binding is not flagged", func(t *testing.T) {
		source := `<?php
function run() {
    try {
        doSomething();
    } catch (\Exception $e) {
        echo $e->getMessage();
    }
}
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertNoFindings(t, findings)
	})

	t.Run("closure use binding is not flagged", func(t *testing.T) {
		source := `<?php
function run() {
    $value = 42;
    $fn = function() use ($value) {
        return $value;
    };
}
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertNoFindings(t, findings)
	})

	t.Run("destructuring assignment is not flagged", func(t *testing.T) {
		source := `<?php
function run() {
    [$a, $b] = [1, 2];
    echo $a + $b;
}
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertNoFindings(t, findings)
	})

	t.Run("extract() call skips scope", func(t *testing.T) {
		source := `<?php
function run(array $data) {
    extract($data);
    echo $foo; // $foo might come from extract
}
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertNoFindings(t, findings)
	})

	t.Run("include call skips scope", func(t *testing.T) {
		source := `<?php
function run() {
    include 'config.php';
    echo $configVar; // might come from include
}
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertNoFindings(t, findings)
	})

	t.Run("require call skips scope", func(t *testing.T) {
		source := `<?php
function run() {
    require 'bootstrap.php';
    echo $appVar;
}
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertNoFindings(t, findings)
	})

	t.Run("nil file returns nil", func(t *testing.T) {
		findings := checker.Check(nil, "", nil)
		assertNoFindings(t, findings)
	})
}

// ---- UnusedVariableRule tests ----

func TestUnusedVariableRule(t *testing.T) {
	checker := &UnusedVariableRule{}

	t.Run("used variable not flagged", func(t *testing.T) {
		source := `<?php
function run() {
    $x = 1;
    echo $x;
}
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertNoFindings(t, findings)
	})

	t.Run("unused assignment flagged", func(t *testing.T) {
		source := `<?php
function run() {
    $x = computeSomething();
    return 0;
}
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertFindingCodes(t, findings, []string{"unused-variable"})
		if findings[0].Severity != rule.SeverityHint {
			t.Errorf("expected rule.SeverityHint, got %d", findings[0].Severity)
		}
	})

	t.Run("parameter not flagged even if not read", func(t *testing.T) {
		source := `<?php
function run($unused) {
    return 0;
}
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertNoFindings(t, findings)
	})

	t.Run("variable named $_ not flagged", func(t *testing.T) {
		source := `<?php
function run() {
    $_ = someCall();
    return 0;
}
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertNoFindings(t, findings)
	})

	t.Run("variable named $_foo not flagged", func(t *testing.T) {
		source := `<?php
function run() {
    $_unused = someCall();
    return 0;
}
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertNoFindings(t, findings)
	})

	t.Run("foreach value binding not flagged", func(t *testing.T) {
		source := `<?php
function run(array $items) {
    foreach ($items as $item) {
        // not used — but this is a foreach binding, not a plain variable
    }
}
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertNoFindings(t, findings)
	})

	t.Run("catch binding not flagged", func(t *testing.T) {
		source := `<?php
function run() {
    try {
        doSomething();
    } catch (\Exception $e) {
        // $e not used — but it's a catch binding
    }
}
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertNoFindings(t, findings)
	})

	t.Run("closure-use origin not flagged as unused", func(t *testing.T) {
		source := `<?php
function run() {
    $value = 42;
    $fn = function() use ($value) {
        return $value * 2;
    };
    return $fn();
}
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		// $value is captured by the closure (origin of a BindingClosureUse), not unused
		// $fn is used (called), not unused
		assertNoFindings(t, findings)
	})

	t.Run("closure-use capture variable not flagged", func(t *testing.T) {
		source := `<?php
function run() {
    $value = 42;
    $fn = function() use ($value) {
        // $value is captured but not read inside closure — it's a closure-use binding
        // The outer $value is still "used" because it's the origin of a closure capture
    };
    return $fn();
}
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		// $value outer is the origin of a closure-use binding, so not flagged as unused
		assertNoFindings(t, findings)
	})

	t.Run("extract() call skips scope", func(t *testing.T) {
		source := `<?php
function run(array $data) {
    extract($data);
    $local = 1;
    return 0;
}
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		assertNoFindings(t, findings)
	})

	t.Run("unused has unnecessary tag", func(t *testing.T) {
		source := `<?php
function run() {
    $x = 1;
    return 0;
}
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		if len(findings) != 1 {
			t.Fatalf("expected 1 finding, got %d", len(findings))
		}
		hasTag := false
		for _, tag := range findings[0].Tags {
			if tag == TagUnnecessary {
				hasTag = true
			}
		}
		if !hasTag {
			t.Error("expected TagUnnecessary")
		}
	})

	t.Run("nil file returns nil", func(t *testing.T) {
		findings := checker.Check(nil, "", nil)
		assertNoFindings(t, findings)
	})

	t.Run("reference assignment not flagged", func(t *testing.T) {
		source := `<?php
function run() {
    $original = 1;
    $ref = &$original;
    return $original;
}
`
		file := parser.ParseFile(source, token.Latest)
		findings := checker.Check(file, source, nil)
		// $ref is a reference binding — should not be flagged
		// $original is used (by reference and returned)
		assertNoFindings(t, findings)
	})
}

func TestUndefinedVariableComparisonsAndReassignment(t *testing.T) {
	source := `<?php
function f($p) {
    $x = 1;
    $x = 2;
    if ($x === 1 || $x == 2 || $x !== 3 || $x != 4 || $x <= 5 || $x >= 6 || ($x <=> 7)) {
        return $p === 1;
    }
    foo($y = 1);
    foo($y = 2);
    return $y;
}
`
	if findings := checkUndefinedVariables(nil, source, nil, false, false, nil); len(findings) != 0 {
		t.Errorf("unexpected findings: %+v", findings)
	}

	source = "<?php\nfunction f() {\n    return $missing === 1;\n}\n"
	findings := checkUndefinedVariables(nil, source, nil, false, false, nil)
	if len(findings) != 1 || findings[0].Message != "Undefined variable $missing" {
		t.Errorf("want $missing reported, got %+v", findings)
	}
}

func TestUnusedVariableCountsComparisonAsRead(t *testing.T) {
	source := "<?php\nfunction f() {\n    $x = 1;\n    return $x === 1;\n}\n"
	if findings := checkUnusedVariables(source, nil); len(findings) != 0 {
		t.Errorf("unexpected findings: %+v", findings)
	}
}

func TestUnusedVariableCountsBracedNameInStringAsRead(t *testing.T) {
	source := "<?php\nfunction f() {\n    $x = 1;\n    return \"${x}\";\n}\n"
	if findings := checkUnusedVariables(source, nil); len(findings) != 0 {
		t.Errorf("unexpected findings: %+v", findings)
	}
}

func TestUndefinedVariableNotFlagged(t *testing.T) {
	cases := map[string]string{
		"array key on write":        "function f($a) { $k = 1; $a[$k] = 2; $this->h[$k] = 3; return $a; }",
		"foreach destructure twice": "function f($x) { foreach ($x as [$a, $b]) { echo $a; } foreach ($x as [$a, $b]) { echo $b; } }",
		"foreach key twice":         "function f($x) { foreach ($x as $k => $v) { echo $k; } foreach ($x as $k => $v) { echo $v; } }",
		"new array by subscript":    "function f() { $a[] = 1; $b['x']['y'] = 2; return [$a, $b]; }",
		"global and static":         "function f() { global $a, $b; static $c; static $d = 1; return [$a, $b, $c, $d]; }",
		"property declarations":     "class C { public $a; protected ?string $b = null, $c; public static $d; function f() { return 1; } }",
		"anonymous class property":  "function f() { return new class(1) { public $a; private int $b; }; }",
		"static property":           "class C { function f() { self::$a = 1; return static::$b; } }",
		"static property after new": "class C { function f($q, $k) { return [new static::$builder($q), new self::$map[$k](), new Foo::$cls, new ($this->factory)::$cls(), new static::$a::$b(), new static\n  ::\n  $c($q)]; } }",
		"out argument":              "function g(&$o) {} function f() { g($o); return $o; }",
		"out argument of a method":  "function f($q) { $q->fetch($o); Foo::fetch($p); new Foo($r); return [$o, $p, $r]; }",
		"out variadic argument":     "function g($a, &...$o) {} function f() { g(1, $o, $p); return [$o, $p]; }",
		"out argument of unknown":   "function f() { unknown_function($o); return $o; }",
		"by-reference closure use":  "function g($cb, $x) {} function f() { g(function () use (&$e) { $e = 1; }, $e); return $e; }",
		// A shell string is a string: what it interpolates isn't read as code.
		"read in a shell string": "function f() { return `ls $dir`; }",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			source := "<?php\n" + body + "\n"
			findings := (&UndefinedVariableRule{}).Check(parser.ParseFile(source, token.Latest), source, nil)
			if len(findings) != 0 {
				t.Errorf("unexpected findings: %+v", findings)
			}
		})
	}
}

func TestUndefinedVariableStillFlagged(t *testing.T) {
	cases := map[string]string{
		"argument of a by-value function": "function g($a) {} function f() { g($missing); }",
		"condition":                       "function f() { if ($missing) { return 1; } }",
		"isset-like keyword":              "function f() { echo($missing); }",
		"array element":                   "function g(&$a) {} function f() { g([$missing]); }",
		"nested expression":               "function g(&$a) {} function f() { g($missing + 1); }",
		"dynamic static method":           "class C { function f() { return self::$missing(); } }",
		"dynamic static method on new":    "class C { function f() { return new Foo()::$missing(); } }",
		"class name of new":               "function f() { return new $missing(1); }",
		"class name property of new":      "function f() { return new $missing->cls(); }",
		"subscript read":                  "function f() { return $missing[0]; }",
		"after a by-value closure use":    "function f() { $cb = function () use (&$e, $missing) { return $e; }; return $missing; }",
		// && is one operator, not two ampersands before a reference.
		"after a logical and": "function f($ok) { return $ok && $missing; }",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			source := "<?php\n" + body + "\n"
			findings := (&UndefinedVariableRule{}).Check(parser.ParseFile(source, token.Latest), source, nil)
			if len(findings) != 1 || findings[0].Message != "Undefined variable $missing" {
				t.Errorf("want $missing reported once, got %+v", findings)
			}
		})
	}
}

func TestUnusedVariableNotFlagged(t *testing.T) {
	cases := map[string]string{
		"parameter default":           "function f($a = null, array $b = []) { return 1; }",
		"closure parameter default":   "function f() { return function ($a = null) { return 1; }; }",
		"promoted parameter":          "class C { function __construct(public string $a = 'x') {} }",
		"property default":            "class C { public $a = 1; protected string $b = 'x'; }",
		"static property write":       "class C { function f($m) { static::$a = $m; } }",
		"read in a string":            "function f() { $a = 1; $b = 2; $c = 3; return \"$a {$b} \\\\$c\"; }",
		"read in a multi-line string": "function f() { $a = 1; return \"x\n  $a\"; }",
		"array key read":              "function f($x) { $k = 1; $x[$k] = 2; return $x; }",
		"captured after an arrow fn":  "function f($x) { $a = 1; $b = array_map(fn ($v) => $v, $x); return function () use ($a, $b) { return 1; }; }",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			source := "<?php\n" + body + "\n"
			if findings := checkUnusedVariables(source, nil); len(findings) != 0 {
				t.Errorf("unexpected findings: %+v", findings)
			}
		})
	}
}

func TestUnusedVariableNotReadByStaticPropertyAfterNew(t *testing.T) {
	source := "<?php\nclass C { function f() { $builder = 1; return new static::$builder(); } }\n"
	if findings := checkUnusedVariables(source, nil); len(findings) != 1 {
		t.Errorf("want $builder reported, got %+v", findings)
	}
}

func TestUnusedVariableEscapedInStringStillFlagged(t *testing.T) {
	source := "<?php\nfunction f() { $a = 1; return \"\\$a\"; }\n"
	if findings := checkUnusedVariables(source, nil); len(findings) != 1 {
		t.Errorf("want $a reported, got %+v", findings)
	}
}

func TestPropertiesOfClassWithSeveralInterfaces(t *testing.T) {
	source := "<?php\nclass C extends B implements D, E\n{\n    public $a;\n    protected ?string $b = null;\n}\n"
	if findings := (&UndefinedVariableRule{}).Check(parser.ParseFile(source, token.Latest), source, nil); len(findings) != 0 {
		t.Errorf("unexpected undefined findings: %+v", findings)
	}
	if findings := checkUnusedVariables(source, nil); len(findings) != 0 {
		t.Errorf("unexpected unused findings: %+v", findings)
	}
}

func TestUndefinedVariableBuiltinOutArguments(t *testing.T) {
	index := symbols.NewIndex()
	index.RegisterBuiltinsForProfile(symbols.BuiltinProfile{PHPVersion: "8.3", Extensions: []string{"pcre", "standard"}})

	for _, call := range []string{"preg_match($p, $s, $o)", "preg_match_all($p, $s, $o)", "str_replace($p, $s, $s, $o)", "exec($p, $o)", "\\preg_match($p, $s, $o)"} {
		source := "<?php\nfunction f($p, $s) { " + call + "; return $o; }\n"
		if findings := (&UndefinedVariableRule{}).Check(parser.ParseFile(source, token.Latest), source, index); len(findings) != 0 {
			t.Errorf("%s: unexpected findings: %+v", call, findings)
		}
	}

	for _, call := range []string{"count($o)", "preg_match($o, $s)", "str_replace($o, $s, $s)", "rawurlencode($o)", "\\rawurlencode($o)"} {
		source := "<?php\nfunction f($s) { return " + call + "; }\n"
		if findings := (&UndefinedVariableRule{}).Check(parser.ParseFile(source, token.Latest), source, index); len(findings) != 1 {
			t.Errorf("%s: want $o reported, got %+v", call, findings)
		}
	}
}

func TestUndefinedVariableOutArgumentsUseTheCallsNamespaceBlock(t *testing.T) {
	source := `<?php
namespace A;
function fill(&$out) {}
function a() { fill($o); return $o; }

namespace B;
function fill($in) {}
function b() { fill($o); return $o; }
`
	var lines []int
	for _, f := range (&UndefinedVariableRule{}).Check(parser.ParseFile(source, token.Latest), source, nil) {
		lines = append(lines, f.StartLine)
	}
	if len(lines) == 0 || slices.ContainsFunc(lines, func(line int) bool { return line != 7 }) {
		t.Errorf("A's fill() writes $o and B's doesn't: findings on lines %v, want only line 7", lines)
	}
}

func TestUndefinedVariableExistenceChecks(t *testing.T) {
	// isset(), empty(), unset() and ?? accept a variable that may not exist.
	safe := `<?php
function walk( $items ) {
    if ( ! isset( $parent_name ) ) { return; }
    if ( isset( $num_posts['post'], $other->prop, $deep['a']['b'] ) ) {}
    if ( empty( $newlevel ) ) {}
    unset( $v_header_list, $tmp['k'] );
    $a = $maybe ?? 'default';
    $b = $cache['key']->value ?? null;
    $c = $obj?->name ?? '';
    $d = ISSET( $Upper );
    $memo ??= [];
    return $items;
}
`
	if got := (&UndefinedVariableRule{}).Check(parser.ParseFile(safe, token.Latest), safe, nil); len(got) != 0 {
		t.Errorf("existence checks reported undefined: %+v", got)
	}

	// Variables evaluated inside them still count: keys, call arguments, the
	// right side of ??, and keys inside empty().
	unsafe := `<?php
function walk() {
    if ( isset( $known[ $key ] ) ) {}
    $x = $maybe ?? $fallback;
    if ( empty( $known[ $str ] ) ) {}
    $y = $cond ? $yes : 'no';
}
`
	got := map[string]bool{}
	for _, f := range (&UndefinedVariableRule{}).Check(parser.ParseFile(unsafe, token.Latest), unsafe, nil) {
		got[strings.TrimPrefix(f.Message, "Undefined variable ")] = true
	}
	for _, want := range []string{"$key", "$fallback", "$str", "$cond", "$yes"} {
		if !got[want] {
			t.Errorf("%s should still be reported; got %v", want, got)
		}
	}
	for _, not := range []string{"$known", "$maybe"} {
		if got[not] {
			t.Errorf("%s is an existence check and should not be reported", not)
		}
	}
}

// Rules given one Shared read the file once between them and find the same
// things as rules that parse it themselves.
func TestSharedParseGivesTheSameFindings(t *testing.T) {
	source := "<?php\nfunction run() {\n    $unused = 1;\n    echo $missing;\n    return;\n    echo 'never';\n}\n"
	file := parser.ParseFile(source, token.Latest)
	shared := &Shared{}
	for _, pair := range [][2]Rule{
		{&UnusedVariableRule{}, &UnusedVariableRule{Shared: shared}},
		{&UndefinedVariableRule{}, &UndefinedVariableRule{Shared: shared}},
		{&UnreachableCodeRule{}, &UnreachableCodeRule{Shared: shared}},
	} {
		alone, together := pair[0].Check(file, source, nil), pair[1].Check(file, source, nil)
		if len(alone) == 0 || len(alone) != len(together) {
			t.Errorf("%v: alone %v, with Shared %v", pair[0].Codes(), alone, together)
		}
	}
	if first := shared.codeTokens(source); first != shared.codeTokens(source) {
		t.Error("the same source should be read once")
	}
}

func TestFunctionsDontSeeTheVariablesAroundThem(t *testing.T) {
	source := `<?php
class A {}
$x = 1;
function f() { return $x; }
function g($y) { return function () { return $y; }; }
function h($z) { return fn() => fn($w) => $z + $w; }
class P { public int $p { set => $value * 2; } }
function k() { $v = 1; return function () { return $v; }; }
`
	file := parser.ParseFile(source, token.Latest)
	var got []string
	for _, f := range (&UndefinedVariableRule{}).Check(file, source, nil) {
		got = append(got, f.Message)
	}
	for _, f := range (&UnusedVariableRule{}).Check(file, source, nil) {
		got = append(got, f.Message)
	}
	want := []string{"Undefined variable $x", "Undefined variable $y", "Undefined variable $v", "Variable $v is assigned but never read"}
	if !slices.Equal(got, want) {
		t.Errorf("findings %q, want %q", got, want)
	}
}

// A file that includes this one reads its top-level variables, so none of them
// can be called unused.
func TestUnusedVariableIgnoresFileScope(t *testing.T) {
	cases := map[string]string{
		"data file":                    "$base = [0x00 => null, '!'];",
		"if and else":                  "if (PHP_OS === 'Linux') { $a = 1; } else { $b = 2; }",
		"alternative if":               "if (PHP_OS === 'Linux'): $a = 1; endif;",
		"loops":                        "for ($i = 0; ; ) { $a = 1; } while (true) { $b = 1; } do { $c = 1; } while (true);",
		"foreach":                      "foreach ([1] as $k => $v) { $a = 1; }",
		"switch":                       "switch (PHP_OS) { case 'Linux': $a = 1; }",
		"try, catch and finally":       "try { $a = 1; } catch (Exception $e) { $b = 1; } finally { $c = 1; }",
		"list":                         "list($a, $b) = [1, 2]; [$c, 'd' => $d] = [1, 'd' => 2];",
		"namespace statement":          "namespace App; $a = 1;",
		"namespace block":              "namespace App { $a = 1; } namespace { $b = 1; if (true) { $c = 1; } }",
		"plain block":                  "{ $a = 1; }",
		"after a function":             "function f() { return 1; } $a = 1;",
		"after a class":                "class C { function f() { return 1; } } $a = 1;",
		"closure assigned to it":       "$a = function () { return 1; };",
		"arrow function assigned":      "$a = fn () => 1;",
		"after inline HTML":            "?><p>Hi</p><?php $a = 1;",
		"argument of a top-level call": "strlen($a = 'x');",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			source := "<?php\n" + body + "\n"
			if findings := (&UnusedVariableRule{}).Check(parser.ParseFile(source, token.Latest), source, nil); len(findings) != 0 {
				t.Errorf("unexpected findings: %+v", findings)
			}
		})
	}
}

// Functions, methods and closures keep their variables to themselves wherever
// they are declared, so theirs are still reported.
func TestUnusedVariableStillFlaggedInsideFunctionsAtFileScope(t *testing.T) {
	cases := map[string]string{
		"function":                      "function f() { $local = 1; }",
		"function in an if":             "if (!function_exists('f')) { function f() { $local = 1; } }",
		"function in a namespace block": "namespace App { function f() { $local = 1; } }",
		"method":                        "class C { function f() { $local = 1; } }",
		"anonymous class method":        "$object = new class { function f() { $local = 1; } };",
		"closure":                       "$run = function () { $local = 1; };",
		"static closure argument":       "array_map(static function ($v) { $local = 1; return $v; }, [1]);",
		"closure in an arrow function":  "$run = fn () => function () { $local = 1; };",
		"arrow function":                "$run = fn () => $local = 1;",
		"same name at the top level":    "$local = 1; function f() { $local = 2; }",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			source := "<?php\n" + body + "\n"
			findings := (&UnusedVariableRule{}).Check(parser.ParseFile(source, token.Latest), source, nil)
			if len(findings) != 1 || findings[0].Message != "Variable $local is assigned but never read" {
				t.Fatalf("want $local reported once, got %+v", findings)
			}
			if want := strings.LastIndex(source, "$local") - len("<?php\n"); findings[0].StartCol != want {
				t.Errorf("reported at column %d, want %d", findings[0].StartCol, want)
			}
		})
	}
}
