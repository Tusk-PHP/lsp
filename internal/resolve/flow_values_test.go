package resolve

import (
	"fmt"
	"strings"
	"testing"
)

// checkMarked checks the type of the variable echoed on each marked line.
func checkMarked(t *testing.T, src string, want map[string]string) {
	t.Helper()
	at := narrowedAt(t, src)
	seen := 0
	for _, line := range strings.Split(src, "\n") {
		_, echo, ok := strings.Cut(line, "echo ")
		if !ok {
			continue
		}
		v, marker, _ := strings.Cut(echo, "; // ")
		seen++
		if got := at(v, marker); got != want[marker] {
			t.Errorf("%s: %s is %q, want %q", marker, v, got, want[marker])
		}
	}
	if seen != len(want) {
		t.Errorf("checked %d reads, want %d", seen, len(want))
	}
}

const flowClasses = `<?php
namespace App;
class Foo { public function next(): Foo {} }
class Bar {}
class Baz {}
`

func TestBranchesThatLeaveAndCoveredSwitches(t *testing.T) {
	checkMarked(t, flowClasses+`
function run(bool $c, int $n, array $list): void {
    $a = new Foo();
    if ($c) { $a = new Bar(); return; }
    echo $a; // return
    foreach ($list as $i) {
        $b = new Foo();
        if ($c) { $b = new Bar(); continue; }
        echo $b; // continue
    }
    $e = new Baz();
    switch ($n) {
        case 1: $e = new Foo(); break;
        default: $e = new Bar();
    }
    echo $e; // switch
}`, map[string]string{"return": `App\Foo`, "continue": `App\Foo`, "switch": `App\Foo|App\Bar`})
}

// A compound assignment gives what its operator does with the value before.
func TestCompoundAssignmentTypes(t *testing.T) {
	checkMarked(t, flowClasses+`
/** @param array<string, Foo> $foos */
function run(bool $c, int $n, array $list, array $foos, float $rate, $raw): void {
    $a = 1; $a += 2;
    echo $a; // int
    $b = 1; $b += 1.5;
    echo $b; // float
    $d = 6; $d /= 2;
    echo $d; // divided
    $e = 1; $e .= 'a';
    echo $e; // concat
    $f = 1; $f .= $raw;
    echo $f; // concat unknown
    $g = 1; $g += $raw;
    echo $g; // plus unknown
    $foos += $raw;
    echo $foos; // array plus unknown
    $h = [1.5, 2]; $h += 1;
    echo $h; // array plus int
    $i = new Foo(); $i -= 1;
    echo $i; // object
    $j = 7; $j %= 2.5; $j <<= 1; $j |= 4; $j &= 6; $j ^= 1; $j >>= 1; $j -= 1; $j *= 2;
    echo $j; // integral
    $k = 2; $k **= 3;
    echo $k; // power
    $l = 1;
    if ($c) { $l += 1.5; }
    echo $l; // maybe
    $m = 0;
    foreach ($list as $x) { $m += $rate; }
    echo $m; // loop
    $o = 0;
    foreach ($list as $x) {
        if ($c) { $o += 1; } else { $o /= 2; }
        $o -= 1;
    }
    echo $o; // loop of several
    $p = null;
    $q = ($p .= 'x');
    echo $q; // as a value
    $r = 1; $s = ($r += 1.5);
    echo $s; // plus as a value
    if (is_int($raw)) {
        $raw += 1.5;
        echo $raw; // after a test
    }
    $u = $c ? 1 : null; $u += 1;
    echo $u; // null
    $v = $c ? 'a' : 1;
    if (is_int($v)) { $v += 1; echo $v; // narrowed operand
    }
    $w = 1; $w += $w;
    echo $w; // itself
    $y = 1; $z = 1.5;
    foreach ($list as $x) { $y += $z; $z += $y; }
    echo $y; // each other
    $aa = 1; $aa .= 'a'; $aa = new Foo();
    echo $aa; // replaced
    $ab = $n;
    while ($c) { if ($n) { $ab = $raw; } $ab += 1; }
    echo $ab; // unknown in a loop
}`, map[string]string{
		"int": "int", "float": "float", "divided": "int|float", "concat": "string", "concat unknown": "string",
		"plus unknown": "", "array plus unknown": "array", "array plus int": "", "object": "",
		"integral": "int", "power": "int", "maybe": "int|float", "loop": "int|float", "loop of several": "int|float",
		"as a value": "string", "plus as a value": "float", "after a test": "float", "null": "int",
		"narrowed operand": "int", "itself": "int", "each other": "", "replaced": `App\Foo`, "unknown in a loop": "",
	})
}

// A static variable starts with its default or what an earlier call left in it.
func TestStaticVariableTypes(t *testing.T) {
	checkMarked(t, flowClasses+`
function none($raw): void { static $a; echo $a; // no default
}
function lazy(): Foo {
    static $a;
    echo $a; // lazy at first
    if ($a === null) { $a = new Foo(); }
    echo $a; // lazy after
}
function fallback(): void {
    static $a = null;
    if ($a !== null) { echo $a; // left by the last call
    }
    $a = new Foo();
}
function counter(): void {
    static $n = 0;
    echo $n; // counter
    $n += 1;
    echo $n; // counted
}
function ratio(): void { static $n = 1; echo $n; // ratio
    $n /= 2; }
function unknown($raw): void { static $a = null; echo $a; // unknown
    $a = $raw; }
function documented($raw): void {
    /** @var array<string, Foo> $a */
    static $a = [];
    echo $a; // documented
    $a = $raw;
}
function bare($raw): void {
    /** @var Foo|null */
    static $a;
    echo $a; // documented without a default
    $a = $raw;
}`, map[string]string{
		"no default": "null", "lazy at first": `App\Foo|null`, "lazy after": `App\Foo|null`, "left by the last call": `App\Foo`,
		"counter": "int", "counted": "int", "ratio": "int|float", "unknown": "",
		"documented": "array", "documented without a default": `App\Foo|null`,
	})
}

// manyWrites is a function with a switch of n cases, each giving $x the value
// value returns, and a read after it.
func manyWrites(n int, value func(i int) string) string {
	var b strings.Builder
	b.WriteString(flowClasses + "function run(int $n, $raw): void {\n    $x = new Foo();\n    switch ($n) {\n")
	for i := range n {
		fmt.Fprintf(&b, "        case %d: $x = %s; break;\n", i, value(i))
	}
	b.WriteString("    }\n    echo $x; // read\n}")
	return b.String()
}

// Past the writes the walk back from a read follows, the value is any the
// variable is ever given.
func TestReadThatManyWritesMayReach(t *testing.T) {
	bar := func(i int) string { return []string{"new Bar()", "new Baz()"}[i%2] }
	tests := []struct {
		name  string
		n     int
		value func(i int) string
		want  string
	}{
		{"a few classes", 100, bar, `App\Foo|App\Bar|App\Baz`},
		{"literals count once", 100, func(i int) string { return fmt.Sprintf("'v%d'", i) }, `App\Foo|string`},
		{"one unknown", 100, func(i int) string {
			if i == 50 {
				return "$raw"
			}
			return bar(i)
		}, ""},
		{"too many classes", 100, func(i int) string { return fmt.Sprintf("new C%d()", i) }, ""},
		{"too many writes", 2000, bar, ""},
		{"writes that read it", 100, func(int) string { return "$x->next()" }, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checkMarked(t, manyWrites(tt.n, tt.value), map[string]string{"read": tt.want})
		})
	}
}

// A static variable written more often than is followed isn't known.
func TestStaticVariableWithTooManyWrites(t *testing.T) {
	src := "<?php\nfunction run() {\n    static $x = 0;\n    echo $x; // read\n" + strings.Repeat("    $x = 1;\n", maxEveryWrite+1) + "}"
	checkMarked(t, src, map[string]string{"read": ""})
}

// Conditional `.=` and `+=` past the limit too.
func TestManyCompoundAssignments(t *testing.T) {
	for op, want := range map[string]string{".= 'a'": "string", "+= 1": "int", "+= 1.5": "int|float"} {
		var b strings.Builder
		b.WriteString("<?php\nfunction run(bool $c) {\n    $x = " + map[bool]string{true: "''", false: "0"}[op[0] == '.'] + ";\n")
		for range 100 {
			fmt.Fprintf(&b, "    if ($c) { $x %s; }\n", op)
		}
		b.WriteString("    echo $x; // read\n}")
		checkMarked(t, b.String(), map[string]string{"read": want})
	}
}
