package analyzer

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
)

// usesAt is what find references without declarations lists for the first
// needle in uri, as "file line:column" sorted, and checks that with them it
// lists the same and the declarations.
func usesAt(t *testing.T, sources map[string]string, uri, needle string, declarations ...string) []string {
	t.Helper()
	a, read := setupRenameAnalyzer(sources)
	refs := a.References(context.Background(), uri, sources[uri], positionOf(t, sources[uri], needle), read)
	format := func(locs []protocol.Location) []string {
		var out []string
		for _, loc := range locs {
			out = append(out, fmt.Sprintf("%s %d:%d", strings.TrimPrefix(loc.URI, "file:///"), loc.Range.Start.Line, loc.Range.Start.Character))
		}
		slices.Sort(out)
		return out
	}
	uses, all := format(refs.Uses()), format(refs.Locations)
	want := slices.Concat(uses, declarations)
	slices.Sort(want)
	if !slices.Equal(all, want) {
		t.Errorf("on %q every reference is %q, want the uses %q and the declarations %q", needle, all, uses, declarations)
	}
	return uses
}

func TestReferenceUsesLeaveOutTheDeclaration(t *testing.T) {
	const a, b = "file:///a.php", "file:///b.php"
	sources := map[string]string{
		a: `<?php
class Zebra { public function run(): void {} }
function foo(Zebra $x) { $x?->run(); return new Zebra(); }
$result = new Zebra(); strlen("abc"); array_slice([1], 0, 2);
class Lonely { const NAME = 1; }
`,
		b: `<?php
/** @var Zebra $z */
$z = foo(new Zebra());
$z->run();
`,
	}
	zebra := []string{"a.php 2:13", "a.php 2:48", "a.php 3:14", "b.php 1:9", "b.php 2:13"}
	for _, c := range []struct {
		uri, at     string
		declaration string
		want        []string
	}{
		{a, "Zebra {", "a.php 1:6", zebra},
		{a, "Zebra $x", "a.php 1:6", zebra},
		{b, "Zebra()", "a.php 1:6", zebra},
		{a, "run()", "a.php 1:30", []string{"a.php 2:30", "b.php 3:4"}},
		{b, "run()", "a.php 1:30", []string{"a.php 2:30", "b.php 3:4"}},
		{a, "foo(", "a.php 2:9", []string{"b.php 2:5"}},
		{a, "Lonely", "a.php 4:6", nil},
		{a, "NAME", "a.php 4:21", nil},
	} {
		if got := usesAt(t, sources, c.uri, c.at, c.declaration); !slices.Equal(got, c.want) {
			t.Errorf("uses of %q in %s = %q, want %q", c.at, c.uri, got, c.want)
		}
	}
}

func TestReferenceUsesOfVariables(t *testing.T) {
	const uri = "file:///v.php"
	sources := map[string]string{uri: `<?php
function f(int $qty) {
    $total = $qty * 2;
    $total = $total + 1;
    $g = function () use ($total) { return $total; };
    foreach ([1] as $row) { echo "${row}"; }
    return fn() => $total + $qty;
}
`}
	for _, c := range []struct {
		at, declaration string
		want            []string
	}{
		{"$qty)", "v.php 1:15", []string{"v.php 2:13", "v.php 6:28"}},
		{"$qty * 2", "v.php 1:15", []string{"v.php 2:13", "v.php 6:28"}},
		{"$total = $qty", "v.php 2:4", []string{"v.php 3:13", "v.php 3:4", "v.php 4:26", "v.php 4:43", "v.php 6:19"}},
		{"$total) {", "v.php 2:4", []string{"v.php 3:13", "v.php 3:4", "v.php 4:26", "v.php 4:43", "v.php 6:19"}},
		{"$total; }", "v.php 2:4", []string{"v.php 3:13", "v.php 3:4", "v.php 4:26", "v.php 4:43", "v.php 6:19"}},
		{"$row)", "v.php 5:20", []string{"v.php 5:36"}},
		{"$g", "v.php 4:4", nil},
	} {
		if got := usesAt(t, sources, uri, c.at, c.declaration); !slices.Equal(got, c.want) {
			t.Errorf("uses of %q = %q, want %q", c.at, got, c.want)
		}
	}
}

func TestReferenceUsesOfMembersDeclaredMoreThanOnce(t *testing.T) {
	const uri, copyURI = "file:///m.php", "file:///copy.php"
	sources := map[string]string{
		uri: `<?php
interface Shape { public function area(): int; }
class Square implements Shape {
    public function __construct(private int $side) { echo $side; }
    public function area(): int { return $this->side; }
}
trait Loud { public function say() {} }
class Horn { use Loud { say as blow; } }
function shade(Shape $s) { return $s->area(); }
`,
		copyURI: "<?php\nif (!function_exists('shade')) {\n    function shade($s) { return $s; }\n}\nshade(1);\n",
	}
	for _, c := range []struct {
		uri, at      string
		declarations []string
		want         []string
	}{
		{uri, "area(): int;", []string{"m.php 1:34", "m.php 4:20"}, []string{"m.php 8:38"}},
		{uri, "area();", []string{"m.php 1:34", "m.php 4:20"}, []string{"m.php 8:38"}},
		{uri, "$side)", []string{"m.php 3:44"}, []string{"m.php 3:58", "m.php 4:48"}},
		{uri, "side; }\n}", []string{"m.php 3:44"}, []string{"m.php 3:58", "m.php 4:48"}},
		{uri, "say()", []string{"m.php 6:29"}, []string{"m.php 7:24"}},
		{copyURI, "shade(1)", []string{"copy.php 2:13", "m.php 8:9"}, []string{"copy.php 4:0"}},
	} {
		if got := usesAt(t, sources, c.uri, c.at, c.declarations...); !slices.Equal(got, c.want) {
			t.Errorf("uses of %q = %q, want %q", c.at, got, c.want)
		}
	}
}

func TestReferenceUsesOfNothing(t *testing.T) {
	const uri = "file:///n.php"
	if got := usesAt(t, map[string]string{uri: "<?php\nstrlen('a');\n"}, uri, "strlen"); len(got) != 0 {
		t.Errorf("a builtin has no uses, got %q", got)
	}
}
