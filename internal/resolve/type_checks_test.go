package resolve

import "testing"

// PHP's is_*() functions narrow the variable they test to what passes where
// they hold, and take what always passes out of it where they don't.
func TestTypeCheckNarrowing(t *testing.T) {
	const classes = `
class User {}
class Plugin { public function __invoke(): void {} }
class Bag implements \Countable, \Traversable {}
`
	for _, c := range []struct{ check, typ, then, otherwise string }{
		{"is_string", "int|string|array", "string", "int|array"},
		{"is_string", "class-string<User>|int", `class-string<App\User>`, "int"},
		{"is_string", "'asc'|'desc'|null", "'asc'|'desc'", "null"},
		{"is_string", "scalar", "string", "int|float|bool"},
		{"is_string", "array-key", "string", "int"},
		{"is_string", "mixed", "string", "mixed"},
		{"is_string", "?string", "string", "null"},
		{"is_string", "string", "string", "string"},
		{"is_string", "User", "string", `App\User`}, // PHPDoc can be wrong, the check can't
		{"is_string", "callable|int", "string", "callable|int"},
		{"is_int", "int|string", "int", "string"},
		{"is_integer", "int|string", "int", "string"},
		{"is_long", "positive-int|string", "positive-int", "string"},
		{"is_int", "numeric", "int", "float|string"},
		{"is_float", "int|float", "float", "int"},
		{"is_double", "int|float", "float", "int"},
		{"is_bool", "User|false", "false", `App\User`},
		{"is_array", "int|string|array", "array", "int|string"},
		{"is_array", "array<int, User>|User", `array<int, App\User>`, `App\User`},
		{"is_array", "list<string>|string", "list<string>", "string"},
		{"is_array", "iterable<int, User>", `array<int, App\User>`, `Traversable<int, App\User>`},
		{"is_array", "iterable", "array", "Traversable"},
		{"is_array", "array{id: int}|null", "array{id: int}", "null"},
		{"is_object", "User|string", `App\User`, "string"},
		{"is_object", "Missing|int", "Missing", "Missing|int"}, // may be a template
		{"is_object", "\\Vendor\\Missing|int", `Vendor\Missing`, "int"},
		{"is_numeric", "Missing|int", "int|float|string", "Missing"},
		{"is_array", "Missing|list<int>", "list<int>", "Missing"},
		{"is_callable", "Missing|\\Vendor\\Missing", `Vendor\Missing|callable`, `Missing|Vendor\Missing`},
		{"is_array", "(callable&iterable)|int", "callable&iterable", "(callable&iterable)|int"},
		{"is_string", "(Missing&\\Countable)|string", "string", "Missing&Countable"},
		{"is_int", "integer|double|boolean", "integer", "double|boolean"},
		{"is_numeric", "number|resource", "number", "resource"},
		{"is_float", "number|double|boolean", "float|double", "int|boolean"},
		{"is_bool", "boolean|int", "boolean", "int"},
		{"is_object", "iterable<int, User>", `Traversable<int, App\User>`, `array<int, App\User>`},
		{"is_object", "callable|int", "object", "callable|int"},
		{"is_object", "(User&\\Countable)|int", `App\User&Countable`, "int"},
		{"is_object", "object|int", "object", "int"},
		{"is_countable", "object|int", "object", "object|int"},
		{"is_object", "mixed", "object", "mixed"},
		{"is_callable", "string|array|User|int|null", `string|array|App\User`, `string|array|App\User|int|null`},
		{"is_callable", "\\Closure|int", "Closure", "int"},
		{"is_callable", "Plugin|string", `App\Plugin|string`, "string"},
		{"is_callable", "callable|null", "callable", "null"},
		{"is_callable", "mixed", "callable", "mixed"},
		{"is_iterable", "array|Bag|User|int", `array|App\Bag|App\User`, `App\User|int`},
		{"is_iterable", "iterable|int", "iterable", "int"},
		{"is_iterable", "mixed", "iterable", "mixed"},
		{"is_countable", "array|Bag|User|string", `array|App\Bag|App\User`, `App\User|string`},
		{"is_countable", "mixed", "array|Countable", "mixed"},
		{"is_numeric", "int|string|array", "int|string", "string|array"},
		{"is_numeric", "numeric-string|User", "numeric-string", `App\User`},
		{"is_numeric", "mixed", "int|float|string", "mixed"},
		{"is_scalar", "int|string|bool|User|null", "int|string|bool", `?App\User`},
		{"is_scalar", "mixed", "int|float|string|bool", "mixed"},
		{"is_null", "?User", "null", `App\User`},
		{"is_null", "User|int|null", "null", `App\User|int`},
		{"IS_NULL", "?User", "null", `App\User`},
		{"\\is_null", "?User", "null", `App\User`},
		{"is_resource", "User|int", `App\User|int`, `App\User|int`}, // not one that narrows
		{"is_string", "key-of<User::ALL>|int", "string", ""},
	} {
		src := "<?php\nnamespace App;" + classes + `
/** @param ` + c.typ + ` $x */
function branches($x): void {
    if (` + c.check + `($x)) {
        echo $x; // then
    } else {
        echo $x; // else
    }
    if (!` + c.check + `($x)) {
        echo $x; // negated
        return;
    }
    echo $x; // guard
}
`
		typed, _ := assignedTypesWith(t, src, func(r *Resolver) { r.Index.RegisterBuiltins() })
		for _, at := range []struct{ marker, want string }{
			{"then", c.then}, {"else", c.otherwise}, {"negated", c.otherwise}, {"guard", c.then},
		} {
			want := at.want
			if got := nullLast(typed("$x", at.marker)); want != "" && got != want {
				t.Errorf("%s($x) on %s, %s: got %q, want %q", c.check, c.typ, at.marker, got, want)
			}
		}
	}
}

// nullLast writes a type that is only null, or nullable, with the null in it.
func nullLast(s string) string {
	if s == "" {
		return "null"
	}
	return s
}

// A check narrows wherever instanceof does.
func TestTypeCheckNarrowingForms(t *testing.T) {
	src := `<?php
namespace App;
class User { public function name(): string { return ''; } }
function run(User|string|null $a, User|string $b, User|string $c, User|string $d, User|string|int $e, User|string $f, User|string $g, User|array $h, $k): void {
    $ok = is_object($a) && $a; // and
    $no = !is_object($a) || $a; // or
    $t = is_string($b) ? $b : null; // ternary
    $m = match (true) {
        is_string($c) => $c, // match arm
        default => $c, // match default
    };
    assert(is_string($d));
    echo $d; // assert
    while (is_string($f)) {
        echo $f; // while
    }
    switch (true) {
        case is_string($e):
        case is_int($e):
            echo $e; // cases
            break;
        case isset($e) && is_object($e):
            echo $e; // case and
            break;
    }
    if (is_string($g) || is_int($g)) {
        echo $g; // either
    }
    if (is_string($g) && $g !== '') {
        echo $g; // with another test
    }
    if (is_array($r = $h)) {
        echo $r; // assigned in the test
    }
    if ($h) {
    } elseif (is_string($g)) {
        echo $g; // elseif
    }
    if (is_string($h)) {
        echo $g; // another variable
    }
    if (is_string($k)) {
        echo $k; // untyped
    } else {
        echo $k; // untyped else
    }
}
`
	at := narrowedAt(t, src)
	for _, c := range []struct{ v, marker, want string }{
		{"$a", "and", `App\User`},
		{"$a", "or", `App\User`},
		{"$b", "ternary", "string"},
		{"$c", "match arm", "string"},
		{"$c", "match default", `App\User|string`},
		{"$d", "assert", "string"},
		{"$f", "while", "string"},
		{"$e", "cases", "int|string"},
		{"$e", "case and", `App\User`},
		{"$g", "either", `App\User|string`},
		{"$g", "with another test", "string"},
		{"$r", "assigned in the test", "array"},
		{"$g", "elseif", "string"},
		{"$k", "untyped", "string"},
		{"$k", "untyped else", ""},
		{"$g", "another variable", `App\User|string`},
	} {
		if got := at(c.v, c.marker); got != c.want {
			t.Errorf("%s at %q: got %q, want %q", c.v, c.marker, got, c.want)
		}
	}
}

// Calls that say nothing about the variable: a function of the same name in
// the namespace, a first-class callable, a spread, and is_callable() asked
// only about the syntax or for the name.
func TestTypeCheckCallsThatDontNarrow(t *testing.T) {
	src := `<?php
namespace App;
class User {}
function is_string($x): bool { return true; }
function run(User|string $x, $m): void {
    if (is_string($x)) {
        echo $x; // own function
    }
    if (\is_string($x)) {
        echo $x; // global function
    }
    if (Other\is_int($x)) {
        echo $x; // qualified
    }
    if (is_int(...)) {
        echo $x; // first class
    }
    if (is_int(...$x)) {
        echo $x; // spread
    }
    if (is_int()) {
        echo $x; // no argument
    }
    if (is_callable($m, true)) {
        echo $m; // syntax only
    }
}
`
	at := narrowedAt(t, src)
	for _, c := range []struct{ v, marker, want string }{
		{"$x", "own function", `App\User|string`},
		{"$x", "global function", "string"},
		{"$x", "qualified", `App\User|string`},
		{"$x", "first class", `App\User|string`},
		{"$x", "spread", `App\User|string`},
		{"$x", "no argument", `App\User|string`},
		{"$m", "syntax only", ""},
	} {
		if got := at(c.v, c.marker); got != c.want {
			t.Errorf("%s at %q: got %q, want %q", c.v, c.marker, got, c.want)
		}
	}
}

// isset() rules null out where it holds and leaves only null where it
// doesn't; empty() rules out null and false where it fails, and says nothing
// where it holds, since ”, 0 and [] are empty too.
func TestIssetAndEmptyNarrowing(t *testing.T) {
	src := `<?php
namespace App;
class User { public ?User $friend = null; }
function run(?User $a, ?User $b, ?User $c, ?User $d, User|false|null $e, string|null $f, ?User $g, ?User $h, ?User $i, ?User $j): void {
    if (isset($a)) {
        echo $a; // isset
    } else {
        echo $a; // isset else
    }
    if (!isset($a)) {
        echo $a; // not isset
    }
    if (!isset($b)) {
        return;
    }
    echo $b; // isset guard
    if (isset($c)) {
        return;
    }
    echo $c; // isset return
    if (isset($d, $g)) {
        echo $d; // isset several
        echo $g; // isset several last
    } else {
        echo $d; // isset several else
    }
    if (!empty($e)) {
        echo $e; // not empty
    } else {
        echo $e; // empty
    }
    if (empty($f)) {
        return;
    }
    echo $f; // empty guard
    if (isset($h->friend)) {
        echo $h; // isset property
    }
    if (empty($h->friend)) {
        echo $h; // empty property
    }
    $v = isset($i) ? $i : null; // isset ternary
    switch (true) {
        case !empty($j):
            break;
        case isset($j):
            echo $j; // isset case
    }
}
`
	at := narrowedAt(t, src)
	for _, c := range []struct{ v, marker, want string }{
		{"$a", "isset", `App\User`},
		{"$a", "isset else", "null"},
		{"$a", "not isset", "null"},
		{"$b", "isset guard", `App\User`},
		{"$c", "isset return", "null"},
		{"$d", "isset several", `App\User`},
		{"$g", "isset several last", `App\User`},
		{"$d", "isset several else", `App\User|null`},
		{"$e", "not empty", `App\User`},
		{"$e", "empty", `App\User|false|null`},
		{"$f", "empty guard", "string"},
		{"$h", "isset property", `App\User|null`},
		{"$h", "empty property", `App\User|null`},
		{"$i", "isset ternary", `App\User`},
		{"$j", "isset case", `App\User`},
	} {
		if got := at(c.v, c.marker); got != c.want {
			t.Errorf("%s at %q: got %q, want %q", c.v, c.marker, got, c.want)
		}
	}
}

// A test stops holding where the variable is given another value, also by a
// call it's passed to by reference and by the previous turn of a loop.
func TestNarrowingEndsAtAWrite(t *testing.T) {
	src := `<?php
namespace App;
class User {}
function fill(&$x): void {}
function run(?string $m, User|string $a, User|string $b, User|string $c, User|string $d): void {
    if (!isset($m)) {
        $m = 'x';
        echo $m; // assigned
    }
    if (is_string($a)) {
        $a = new User();
        echo $a; // reassigned
    }
    if (is_string($b)) {
        while (true) {
            echo $b; // loop
            $b = new User();
        }
    }
    if (is_string($c)) {
        foreach ([1, 2] as $n) {
            if (is_string($c)) {
                echo $c; // tested in the loop
            }
            $c = new User();
        }
    }
    while (is_string($d)) {
        echo $d; // loop condition
        $d = new User();
    }
}
function matches(string $s): void {
    if (!isset($found)) {
        preg_match('/x/', $s, $found);
        echo $found; // by reference
    }
}
`
	at := narrowedAt(t, src)
	for _, c := range []struct{ v, marker, want string }{
		{"$m", "assigned", "string"},
		{"$a", "reassigned", `App\User`},
		{"$b", "loop", `App\User|string`},
		{"$c", "tested in the loop", "string"},
		{"$d", "loop condition", "string"},
	} {
		if got := at(c.v, c.marker); got != c.want {
			t.Errorf("%s at %q: got %q, want %q", c.v, c.marker, got, c.want)
		}
	}
	if got := at("$found", "by reference"); got == "null" {
		t.Error("$found is null after preg_match() filled it")
	}
}

// Cases that fall through give the union of what each says, null included.
func TestNarrowingCasesWithNull(t *testing.T) {
	src := `<?php
namespace App;
class User {}
function run(User|string|null $x, User|string|null $y): void {
    switch (true) {
        case is_null($x):
        case $x instanceof User:
            echo $x; // is_null first
    }
    switch (true) {
        case $y instanceof User:
        case $y === null:
            echo $y; // null last
    }
}
`
	at := narrowedAt(t, src)
	for _, c := range []struct{ v, marker string }{{"$x", "is_null first"}, {"$y", "null last"}} {
		if got := at(c.v, c.marker); got != `App\User|null` {
			t.Errorf("%s at %q: got %q, want App\\User|null", c.v, c.marker, got)
		}
	}
}
