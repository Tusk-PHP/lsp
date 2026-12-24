package diagnostics

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/config"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func analyzeUnknowns(t *testing.T, src string) []string {
	t.Helper()
	idx := symbols.NewIndex()
	idx.RegisterBuiltins()
	idx.IndexFile("file:///Cases.php", src)
	idx.MarkReady()
	p := NewProvider(idx, "none", "/tmp", nil, config.DefaultConfig())
	p.ResolveTypes(nil)
	var got []string
	for _, d := range p.Analyze("file:///Cases.php", src) {
		if strings.HasPrefix(d.Message, "Unknown") || strings.HasPrefix(d.Message, "Undefined") {
			got = append(got, d.Message)
		}
	}
	return got
}

// What calling a Closure or callable gives is checked, not the Closure: one
// without a signature gives nothing known, so nothing is reported.
func TestCallingAClosureChecksWhatItReturns(t *testing.T) {
	got := analyzeUnknowns(t, `<?php
namespace App;

class Foo { public function fooOnly(): int { return 1; } }

class Cases
{
    public function run(\Closure $make, callable $c): void
    {
        $make('x')->boot();
        $c('x')->boot();
        $f = \Closure::bind(static function ($k) { return new Foo(); }, null, Foo::class);
        $f(1)->fooOnly();
        $h = $make;
        $h()->anything();
    }
}
`)
	if len(got) != 0 {
		t.Errorf("got\n  %s\nwant nothing", strings.Join(got, "\n  "))
	}
}

// The parameters of a method that returns by reference are defined.
func TestReturnByReferenceParametersAreDefined(t *testing.T) {
	got := analyzeUnknowns(t, `<?php
namespace App;

class Cases
{
    private array $data = [];

    public function &__get($name): mixed
    {
        $v = $this->data[$name];
        return $v;
    }
}
`)
	if len(got) != 0 {
		t.Errorf("got\n  %s\nwant nothing", strings.Join(got, "\n  "))
	}
}

// A closure's parameter is its own variable, even when the scope around it
// has one of the same name, as a catch variable often does: its members are
// checked against the parameter's type.
func TestClosureParameterShadowsOuterVariable(t *testing.T) {
	got := analyzeUnknowns(t, `<?php
namespace App;

class Outer extends \Exception {}
class Inner { public function path(): string { return ''; } }

class Cases
{
    public function run(array $list): void
    {
        try {
            $list = [];
        } catch (Outer $e) {
            array_map(static fn (Inner $e) => $e->path(), $list);
            array_map(function (Inner $e) { return $e->path(); }, $list);
            $e->nope();
        }
    }
}
`)
	want := []string{"Unknown member 'nope' on 'Outer'"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

// A closure with a signature, written or worked out, is a Closure: it has
// that class's members, not those of what calling it gives.
func TestMembersOfATypedClosure(t *testing.T) {
	got := analyzeUnknowns(t, `<?php
namespace App;

class Foo { public function fooOnly(): int { return 1; } }

function make(): Foo { return new Foo(); }

class Cases
{
    /** @var \Closure(): Foo */
    private \Closure $prop;

    /**
     * @param \Closure(int): Foo $doc
     * @param callable(int): Foo $callable
     * @param (\Closure(): Foo)|Foo $either
     */
    public function run(\Closure $doc, callable $callable, $either, bool $b): void
    {
        $doc->inDoc();
        $this->prop->inProp();
        $first = make(...);
        $first->inFirst();
        $method = $this->give(...);
        $method->inMethod();
        $arrow = fn (): Foo => new Foo();
        $arrow->inArrow();
        $closure = function () { return new Foo(); };
        $closure->inClosure();
        $union = fn () => $b ? new Foo() : new \DateTime();
        $union->inUnion();

        $doc(1)->fooOnly();
        $doc->call($this)->fooOnly();
        $doc->bindTo($this);
        $doc->__invoke(1);
        \Closure::bind($doc, $this);
        if (method_exists($arrow, 'extra')) { $arrow->extra(); }
        $callable->fooOnly();
        $either->fooOnly();
    }

    private function give(): Foo { return new Foo(); }
}
`)
	var want []string
	for _, m := range []string{"inDoc", "inProp", "inFirst", "inMethod", "inArrow", "inClosure", "inUnion"} {
		want = append(want, "Unknown member '"+m+"' on 'Closure'")
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

// A namespace's own Closure isn't PHP's, and \Closure still is.
func TestTypedClosureInANamespaceWithItsOwn(t *testing.T) {
	got := analyzeUnknowns(t, `<?php
namespace App;

class Closure { public function own(): void {} }

/**
 * @param Closure(int): int $mine
 * @param \Closure(int): int $php
 */
function run($mine, $php): void
{
    $mine->own();
    $php->own();
}
`)
	if want := "Unknown member 'own' on 'Closure'"; len(got) != 1 || got[0] != want {
		t.Errorf("got %q, want only %q", got, want)
	}
}
