package resolve

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

const propertyClasses = `<?php
namespace App;
class User { public string $name = ''; public function save(): void {} }
class Admin extends User { public function grant(): void {} }
class Cache { public function get(string $k): string { return ''; } }
/** @phpstan-assert Admin $x */
function must_be_admin($x): void {}
/** @phpstan-assert-if-true Admin $x */
function is_admin($x): bool { return true; }
function reset_it(&$x): void {}
function show($x, $y = null): void {}
`

// propertyTypes gives the type of a property where a line marked with a
// comment reads it: the last read of it on that line.
func propertyTypes(t *testing.T, src string) func(property, marker string) string {
	t.Helper()
	idx := symbols.NewIndex()
	idx.RegisterBuiltins()
	idx.IndexFile("file:///a.php", src)
	file := parser.ParseFile(src, token.Latest)
	r := NewEngine(idx).Resolver()
	lines := strings.Split(src, "\n")
	return func(property, marker string) string {
		t.Helper()
		for i, line := range lines {
			if !strings.HasSuffix(line, "// "+marker) {
				continue
			}
			var read ast.Expr
			ast.Walk(file.Tree, func(n ast.Node) bool {
				switch n.(type) {
				case *ast.PropertyFetch, *ast.StaticPropertyFetch:
					if at, _ := ast.NewLines(src).Position(n.Bounds().Start); at == i && n.Bounds().Text(src) == property {
						read = n.(ast.Expr)
					}
				}
				return true
			})
			if read == nil {
				t.Fatalf("no read of %s at %q", property, marker)
			}
			return nullLast(r.NodeType(file, read).FullString())
		}
		t.Fatalf("no line marked %q", marker)
		return ""
	}
}

type propertyRead struct{ property, marker, want string }

func checkPropertyReads(t *testing.T, src string, reads []propertyRead) {
	t.Helper()
	typed := propertyTypes(t, src)
	for _, c := range reads {
		if got := typed(c.property, c.marker); got != c.want {
			t.Errorf("%s at %q: got %q, want %q", c.property, c.marker, got, c.want)
		}
	}
}

// inMethod is a method body in a class with the properties the tests read.
func inMethod(body string) string {
	return propertyClasses + `
class Base { public function boot(): void {} }
class Service extends Base {
    private User $user;
    private ?Cache $cache = null;
    private int|string|null $id = null;
    /** @var array<int, User>|null */
    private $list;
    private static ?Cache $shared = null;
    public ?User $owner = null;
    private $untyped;
    public function touch(): void {}
    public static function clear(): void {}
    public function run(Service $other, Service $third, $c, array $rows): void {
` + body + `
    }
}
`
}

// Every test that narrows a variable narrows a property, in the branch it
// guards and after an early return.
func TestPropertyNarrowing(t *testing.T) {
	checkPropertyReads(t, inMethod(`
        if ($this->user instanceof Admin) {
            show($this->user); // instanceof
        } else {
            show($this->user); // else
        }
        show($this->user); // after the if
        if ($this->cache !== null) {
            show($this->cache); // not null
        } elseif ($this->cache === null) {
            show($this->cache); // null
        }
        if ($this->cache) {
            show($this->cache); // truthy
        }
        if (is_string($this->id)) {
            show($this->id); // is_string
        }
        if (isset($this->id)) {
            show($this->id); // isset
        }
        if (!empty($this->id)) {
            show($this->id); // not empty
        }
        if (is_admin($this->user)) {
            show($this->user); // assert if true
        }
        if ($other->owner instanceof Admin) {
            show($other->owner); // on a variable
            show($third->owner); // on another variable
            show($this->owner); // on this
        }
        if (self::$shared !== null) {
            show(self::$shared); // self
        }
        if (static::$shared !== null) {
            show(static::$shared); // static
        }
        if ($this->untyped instanceof Admin) {
            show($this->untyped); // untyped
        }
        if ($other?->owner !== null) {
            show($other->owner); // nullsafe
        }
        $a = $this->cache !== null && $this->cache; // and
        $b = $this->cache === null || $this->cache; // or
        $d = $this->cache !== null ? $this->cache : null; // ternary
        $e = match (true) {
            $this->user instanceof Admin => $this->user, // match arm
            default => null,
        };
        switch (true) {
            case $this->user instanceof Admin:
                show($this->user); // case
        }
        while ($this->cache !== null) {
            show($this->cache); // while
            $this->touch();
        }
`), []propertyRead{
		{"$this->user", "instanceof", `App\Admin`},
		{"$this->user", "else", `App\User`},
		{"$this->user", "after the if", `App\User`},
		{"$this->cache", "not null", `App\Cache`},
		{"$this->cache", "null", "null"},
		{"$this->cache", "truthy", `App\Cache`},
		{"$this->id", "is_string", "string"},
		{"$this->id", "isset", "int|string"},
		{"$this->id", "not empty", "int|string"},
		{"$this->user", "assert if true", `App\Admin`},
		{"$other->owner", "on a variable", `App\Admin`},
		{"$third->owner", "on another variable", `?App\User`},
		{"$this->owner", "on this", `?App\User`},
		{"self::$shared", "self", `App\Cache`},
		{"static::$shared", "static", `App\Cache`},
		{"$this->untyped", "untyped", `App\Admin`},
		{"$other->owner", "nullsafe", `App\User`},
		{"$this->cache", "and", `App\Cache`},
		{"$this->cache", "or", `App\Cache`},
		{"$this->cache", "ternary", `App\Cache`},
		{"$this->user", "match arm", `App\Admin`},
		{"$this->user", "case", `App\Admin`},
		{"$this->cache", "while", `App\Cache`},
	})
}

// After a guard, the property keeps what the guard says until something that
// may change it.
func TestPropertyNarrowingEnds(t *testing.T) {
	const guard = "        if (!$this->user instanceof Admin) { return; }\n"
	const admin, user = `App\Admin`, `App\User`
	for _, c := range []struct{ name, between, want string }{
		{"nothing", "", admin},
		{"a call on the property's value", "$this->user->grant();", admin},
		{"a call on another object", "$other->touch();", admin},
		{"a function", "strlen('a');", admin},
		{"the property as an argument", "show($this->user);", admin},
		{"another property", "$this->cache = null;", admin},
		{"a property of the value", "$this->user->name = 'a';", admin},
		{"the same property of another object", "$other->user = new User();", admin},
		{"a callable made of a method", "$f = $this->touch(...);", admin},
		{"a named function's own $this", "$o = new class { function f() { $this->touch(); } };", admin},
		{"a call before throwing", "if ($c) { $this->touch(); throw new \\Exception(); }", admin},
		{"a call in a return", "if ($c) return $this->touch();", admin},
		{"a call in a case that returns", "switch ($c) { case 1: $this->touch(); return; }", admin},

		{"an assignment", "$this->user = new User();", user},
		{"a compound assignment", "$this->user ??= new User();", user},
		{"an assignment by name", "$this->$c = new User();", user},
		{"an assignment to an element", "$this->user['a'] = 1;", user},
		{"a reference to it", "$r = &$this->user;", user},
		{"a reference in an array", "$r = [&$this->user];", user},
		{"destructuring", "[$x, [$this->user]] = $c;", user},
		{"an increment", "$this->user++;", user},
		{"a decrement before it", "--$this->user;", user},
		{"unset", "unset($this->user);", user},
		{"a foreach into it", "foreach ($c as $this->user) {}", user},
		{"a foreach key into it", "foreach ($c as $this->user => $v) {}", user},
		{"a foreach by reference", "foreach ($this->user as &$v) {}", user},
		{"a call by reference", "reset_it($this->user);", user},
		{"a call on $this", "$this->touch();", user},
		{"a call on self", "self::clear();", user},
		{"a call on parent", "parent::boot();", user},
		{"a nested call on $this", "show(1, $this->touch());", user},
		{"$this passed to a function", "show($this);", user},
		{"$this passed to a method", "$other->run($this, $this, 1, []);", user},
		{"$this passed to a constructor", "$x = new \\ArrayObject($this);", user},
		{"$this passed to a static method", "Service::clear($this);", user},
		{"a call in a closure", "$f = function () { $this->touch(); };", user},
		{"a call in a branch", "if ($c) { $this->touch(); }", user},
		{"a call in an else", "if ($c) { return; } else { $this->touch(); }", user},
		{"a call in a condition", "if ($this->touch()) { return; }", user},
		{"a call before a throw that is caught", "try { if ($c) { $this->touch(); throw new \\Exception(); } } catch (\\Exception $e) {}", user},
		{"a call before leaving a loop", "foreach ($rows as $row) { if ($row) { $this->touch(); break; } }", user},
		{"a call in a case that breaks", "switch ($c) { case 1: $this->touch(); break; }", user},
	} {
		src := inMethod(guard + "        " + c.between + "\n        show($this->user); // read")
		if got := propertyTypes(t, src)("$this->user", "read"); got != c.want {
			t.Errorf("after %s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestPropertyNarrowingEndsOnAVariable(t *testing.T) {
	for _, c := range []struct{ between, want string }{
		{"", `App\Admin`},
		{"$third->touch();", `App\Admin`},
		{"$other->owner->save();", `App\Admin`},
		{"$other->touch();", `?App\User`},
		{"$this->touch();", `?App\User`},
		{"show($other);", `?App\User`},
		{"$other = $third;", `?App\User`},
		{"$other->owner = null;", `?App\User`},
	} {
		src := inMethod("if (!$other->owner instanceof Admin) { return; }\n" + c.between + "\nshow($other->owner); // read")
		if got := propertyTypes(t, src)("$other->owner", "read"); got != c.want {
			t.Errorf("after %q: got %q, want %q", c.between, got, c.want)
		}
	}
	for _, c := range []struct{ between, want string }{
		{"", `App\Cache`},
		{"$other->touch();", `App\Cache`},
		{"$x = $other->shared = null;", `App\Cache`},
		{"static::$shared = null;", `?App\Cache`},
		{"static::clear();", `?App\Cache`},
		{"$this->touch();", `?App\Cache`},
	} {
		src := inMethod("if (self::$shared === null) { return; }\n" + c.between + "\nshow(self::$shared); // read")
		if got := propertyTypes(t, src)("self::$shared", "read"); got != c.want {
			t.Errorf("self::$shared after %q: got %q, want %q", c.between, got, c.want)
		}
	}
	src := inMethod("if (Service::$shared === null) { return; }\nshow(Service::$shared); // named\nService::clear();\nshow(Service::$shared); // cleared")
	checkPropertyReads(t, src, []propertyRead{
		{"Service::$shared", "named", `App\Cache`},
		{"Service::$shared", "cleared", `?App\Cache`},
	})
}

// What changes the property only where the read isn't doesn't end it, and what
// a loop does later reaches the read on its next turn.
func TestPropertyNarrowingFollowsTheFlow(t *testing.T) {
	checkPropertyReads(t, inMethod(`
        if ($this->cache === null) {
            $this->touch();
        } elseif ($c) {
            show($this->cache); // elseif after a changed branch
        } else {
            show($this->cache); // else after a changed branch
        }
        if ($this->cache === null) {
            $this->touch();
        } else {
            show($this->cache); // else of null
        }
        if ($this->cache !== null) {
            $this->touch();
            show($this->cache); // changed in the branch
        }
        if ($this->cache !== null && $this->touch()) {
            show($this->cache); // changed after the test
        }
        if ($this->touch() && $this->cache !== null) {
            show($this->cache); // changed before the test
        }
        if ($this->cache !== null) {
            $this->run(show($this->cache), $this, 1, []); // in a call on this
        }
        if ($this->cache !== null) {
            $this->cache = show($this->cache); // in its own assignment
        }
        if ($this->cache !== null) {
            $x = $c ? $this->touch() : $this->cache; // other side of a ternary
            }
        if ($this->owner !== null) {
            $x = match ($c) {
                1 => $this->touch(),
                2 => $this->owner, // other match arm
                $this->touch() => 1,
                default => $this->owner, // arm after a changing condition
            };
        }
        if ($this->owner !== null) {
            switch ($c) {
                case 1:
                    $this->touch();
                    break;
                case 2:
                    show($this->owner); // other case
                    $this->touch();
                case 3:
                    show($this->owner); // case fallen into
            }
        }
        if ($this->owner !== null) {
            foreach ($rows as $row) {
                show($this->owner); // loop that changes it later
                if ($this->owner !== null) {
                    show($this->owner); // tested in the loop
                }
                $this->touch();
            }
        }
        if ($this->owner !== null) {
            foreach ($rows as $row) {
                show($this->owner); // loop that changes nothing
                if ($row) {
                    $this->touch();
                    return;
                }
            }
        }
        if ($this->owner !== null) {
            foreach ($rows as $row) {
                if ($row) {
                    $this->touch();
                    continue;
                }
                show($this->owner); // loop changed on its next turn
            }
        }
        foreach ($rows as $row) {
            if ($this->owner === null) {
                $this->touch();
                continue;
            }
            show($this->owner); // guard in the loop
        }
        if ($this->owner !== null) {
            try {
                if ($c) {
                    $this->touch();
                    throw new \Exception();
                }
                show($this->owner); // in the try
            } catch (\Exception $e) {
                show($this->owner); // in the catch
            }
        }
        if ($this->owner !== null) {
            $f = fn() => $this->owner; // arrow function
            $g = function () {
                show($this->owner); // closure
                if ($this->owner instanceof Admin) {
                    show($this->owner); // test in the closure
                }
            };
        }
`), []propertyRead{
		{"$this->cache", "elseif after a changed branch", `?App\Cache`},
		{"$this->cache", "else of null", `App\Cache`},
		{"$this->cache", "changed in the branch", `?App\Cache`},
		{"$this->cache", "changed after the test", `?App\Cache`},
		{"$this->cache", "changed before the test", `App\Cache`},
		{"$this->cache", "in a call on this", `App\Cache`},
		{"$this->cache", "in its own assignment", `App\Cache`},
		{"$this->cache", "other side of a ternary", `App\Cache`},
		{"$this->owner", "other match arm", `App\User`},
		{"$this->owner", "arm after a changing condition", `?App\User`},
		{"$this->owner", "other case", `App\User`},
		{"$this->owner", "case fallen into", `?App\User`},
		{"$this->owner", "loop that changes it later", `?App\User`},
		{"$this->owner", "tested in the loop", `App\User`},
		{"$this->owner", "loop that changes nothing", `App\User`},
		{"$this->owner", "loop changed on its next turn", `?App\User`},
		{"$this->owner", "guard in the loop", `App\User`},
		{"$this->owner", "in the try", `App\User`},
		{"$this->owner", "in the catch", `?App\User`},
		{"$this->owner", "arrow function", `?App\User`},
		{"$this->owner", "closure", `?App\User`},
		{"$this->owner", "test in the closure", `App\Admin`},
	})
}

// A call that asserts the property narrows it even when it's a call on $this,
// as PHPUnit's assertions are, and an assignment's test is on what it assigned.
func TestPropertyNarrowingByCallsAndAssignments(t *testing.T) {
	checkPropertyReads(t, inMethod(`
        must_be_admin($this->user);
        show($this->user); // asserted
        $this->user = new User();
        show($this->user); // assigned
        $this->assertInstanceOf(Admin::class, $this->user);
        show($this->user); // phpunit
        assert($this->cache !== null);
        show($this->cache); // assert
        if (($this->owner = $other->owner) instanceof Admin) {
            show($this->owner); // assigned in the test
        }
        if ($this->id === null) {
            $this->id = 1; // target
        }
`), []propertyRead{
		{"$this->user", "asserted", `App\Admin`},
		{"$this->user", "assigned", `App\User`},
		{"$this->user", "phpunit", `App\Admin`},
		{"$this->cache", "assert", `App\Cache`},
		{"$this->owner", "assigned in the test", `App\Admin`},
		{"$this->id", "target", "int|string|null"},
	})
}

// Code still being typed has nodes missing: reading it must not panic, and
// the test before it still holds.
func TestPropertyNarrowingInUnfinishedCode(t *testing.T) {
	for _, broken := range []string{
		"if () {} elseif () {} else", "foreach ($c as ) {}", "switch () { case : }", "$x = match () { => 1 };", "[, $x, ] = $c;",
		"$x = $c ? : ;", "show(, );", "new ;", "$other->;", "Service::;", "unset();", "isset();", "$x = ;", "try {} catch {}", "while () {}",
	} {
		src := inMethod("if (!$this->user instanceof Admin) { return; }\n" + broken + "\nshow($this->user); // read")
		if got := propertyTypes(t, src)("$this->user", "read"); got != `App\Admin` && got != `App\User` {
			t.Errorf("after %q: got %q", broken, got)
		}
	}
	for _, body := range []string{"$this->cache->", "$this->", "if ($this->cache && $this->cache->", "$this->cache ="} {
		src := inMethod("if ($this->cache !== null) {\nshow($this->cache); // read\n" + body)
		if got := propertyTypes(t, src)("$this->cache", "read"); got != `App\Cache` {
			t.Errorf("before %q: got %q", body, got)
		}
	}
}

// By reference, an argument counts by the parameter it's for.
func TestPropertyPassedByReference(t *testing.T) {
	const decl = "\nfunction second($a, &$b): void {}\nfunction all(&...$all): void {}\n"
	for _, c := range []struct{ call, want string }{
		{"second($this->user, $x);", `App\Admin`},
		{"second($x, $this->user);", `App\User`},
		{"second(b: $this->user, a: 1);", `App\User`},
		{"second(a: $this->user, b: $x);", `App\Admin`},
		{"all($x, $y, $this->user);", `App\User`},
		{"unknown($this->user);", `App\Admin`},
		{"$c($this->user);", `App\Admin`},
	} {
		src := inMethod("if (!$this->user instanceof Admin) { return; }\n"+c.call+"\nshow($this->user); // read") + decl
		if got := propertyTypes(t, src)("$this->user", "read"); got != c.want {
			t.Errorf("after %s: got %q, want %q", c.call, got, c.want)
		}
	}
}

func TestPropertyOfAVariableWithNoValueYet(t *testing.T) {
	src := inMethod("if ($late->owner instanceof Admin) {\nshow($late->owner); // early\n}\n$late = $other;")
	if got := propertyTypes(t, src)("$late->owner", "early"); got != "null" { // no type
		t.Errorf("got %q, want none", got)
	}
}

func TestPropertyTypeAtSaysWhetherATestNarrowedIt(t *testing.T) {
	src := inMethod("show($this->cache);\nif ($this->cache !== null) {\nshow( $this->cache);\n$this->cache->get('a');\n}")
	idx := symbols.NewIndex()
	idx.IndexFile("file:///a.php", src)
	file := parser.ParseFile(src, token.Latest)
	r := NewEngine(idx).Resolver()
	for _, c := range []struct {
		anchor, want string
		narrowed     bool
	}{
		{"show($this->cache", `?App\Cache`, false},
		{"show( $this->cache", `App\Cache`, true},
		{"$this->cache->get", "", false},
	} {
		rt, narrowed := r.PropertyTypeAt(src, at(src, c.anchor), file)
		if rt.FullString() != c.want || narrowed != c.narrowed {
			t.Errorf("at %q: got %q, %v, want %q, %v", c.anchor, rt.FullString(), narrowed, c.want, c.narrowed)
		}
	}
}
