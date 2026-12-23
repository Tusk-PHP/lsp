package resolve

import (
	"strings"
	"testing"
)

// A test says what a variable is also when nothing is known about the value
// it was assigned.
func TestNarrowingAVariableAssignedAnUnknownValue(t *testing.T) {
	src := `<?php
namespace App;
class User { public function name(): string { return ''; } }
class Admin extends User {}
/** @phpstan-assert User $x */
function must_be_user($x): void {}
function run(bool $b, $raw): void {
    $q = unknown_fn();
    echo $q; // before
    if ($q instanceof User) {
        echo $q; // instanceof
    } else {
        echo $q; // instanceof else
    }
    if (is_string($q)) {
        echo $q; // is_string
    }
    if (!isset($q)) {
        echo $q; // not isset
    }
    if ($q === 'a') {
        echo $q; // identical
    }
    if ($q) {
        echo $q; // truthy
    }
    if (($r = unknown_fn()) instanceof User) {
        echo $r; // assigned in the test
    }
    [$d, $e] = unknown_fn();
    if ($d instanceof User) {
        echo $d; // destructured
    }
    $c = $raw;
    must_be_user($c);
    echo $c; // asserted
    if ($b) {
        $s = unknown_fn();
    } else {
        $s = new Admin();
    }
    if ($s instanceof User) {
        echo $s; // several writes
    }
    $g = unknown_fn();
    if (!$g instanceof User) {
        return;
    }
    echo $g; // guard
    $n = $g->name();
    echo $n; // from a narrowed variable
    $o = unknown_fn();
    $o = $o instanceof User ? $o : null; // own right-hand side
    if ($q instanceof User) {
        $q = unknown_fn();
        echo $q; // assigned again
    }
}
`
	at := narrowedAt(t, src)
	for _, c := range []struct{ v, marker, want string }{
		{"$q", "before", ""},
		{"$q", "instanceof", `App\User`},
		{"$q", "instanceof else", ""},
		{"$q", "is_string", "string"},
		{"$q", "not isset", "null"},
		{"$q", "identical", "'a'"},
		{"$q", "truthy", ""},
		{"$r", "assigned in the test", `App\User`},
		{"$d", "destructured", `App\User`},
		{"$c", "asserted", `App\User`},
		{"$s", "several writes", `App\User`},
		{"$g", "guard", `App\User`},
		{"$n", "from a narrowed variable", "string"},
		{"$o", "own right-hand side", `App\User`},
		{"$q", "assigned again", ""},
	} {
		if got := at(c.v, c.marker); got != c.want {
			t.Errorf("%s at %q: got %q, want %q", c.v, c.marker, got, c.want)
		}
	}
}

// More writes than are followed, of values nothing types, leave it unknown, but a test after
// them still says what it is, unless a loop writes it again.
func TestNarrowingAVariableWithTooManyWrites(t *testing.T) {
	var src strings.Builder
	src.WriteString("<?php\nnamespace App;\nclass User {}\nfunction run(int $n): void {\n    $x = 1;\n")
	many := strings.Repeat("    if ($n) { $x = unknown_fn(); }\n", 40)
	src.WriteString(many)
	src.WriteString(`    echo $x; // before
    if ($x instanceof User) {
        echo $x; // tested
        while ($n) {
            echo $x; // written later in the loop
` + many + `        }
    }
}
`)
	at := narrowedAt(t, src.String())
	for _, c := range []struct{ marker, want string }{
		{"before", ""},
		{"tested", `App\User`},
		{"written later in the loop", ""},
	} {
		if got := at("$x", c.marker); got != c.want {
			t.Errorf("$x at %q: got %q, want %q", c.marker, got, c.want)
		}
	}
}
