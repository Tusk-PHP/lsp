package analyzer

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
)

const lensShapes = `<?php
namespace App;
interface Shape { public function area(): int; }
abstract class Base implements Shape {
    abstract protected function name(): string;
    public function area(): int { return 1; }
}
trait Sized { abstract public function size(): int; public function big(): bool { return true; } }
enum Unit { case Cm; public function label(): string { return ''; } }
class Circle extends Base {
    use Sized;
    protected function name(): string { return 'circle'; }
    public function size(): int { return 2; }
}
function draw(Shape $s): int { return $s->area(); }
$anonymous = new class { public function hidden() {} };
`

const lensUses = `<?php
namespace App;
$c = new Circle();
draw($c);
draw($c);
$c->area();
/** @var Shape $d */
$d = Unit::Cm->label();
`

func lensAnalyzer() *Analyzer {
	a, _ := setupRenameAnalyzer(map[string]string{"file:///shapes.php": lensShapes, "file:///uses.php": lensUses})
	return a
}

// lensNamed is source's lens on the declaration fqn.
func lensNamed(t *testing.T, a *Analyzer, uri, source, fqn string, implementations bool) protocol.CodeLens {
	t.Helper()
	for _, lens := range a.CodeLenses(uri, source) {
		if lens.Data.FQN == fqn && lens.Data.Implementations == implementations {
			return lens
		}
	}
	t.Fatalf("no lens on %s (implementations: %v)", fqn, implementations)
	return protocol.CodeLens{}
}

func TestCodeLensesAreAboveEveryClassLikeMethodAndFunction(t *testing.T) {
	a := lensAnalyzer()
	lines := strings.Split(lensShapes, "\n")
	var got []string
	for _, lens := range a.CodeLenses("file:///shapes.php", lensShapes) {
		if lens.Command != nil || lens.Data.URI != "file:///shapes.php" {
			t.Errorf("a listed lens is unresolved and names its document: %+v", lens)
		}
		name := lines[lens.Range.Start.Line][lens.Range.Start.Character:lens.Range.End.Character]
		if lens.Range.Start.Line != lens.Range.End.Line || !strings.HasSuffix(lens.Data.FQN, name) {
			t.Errorf("the lens on %s covers %q, not its name", lens.Data.FQN, name)
		}
		kind := "references"
		if lens.Data.Implementations {
			kind = "implementations"
		}
		got = append(got, strings.TrimPrefix(lens.Data.FQN, `App\`)+" "+kind)
	}
	want := []string{
		"Base references", "Base implementations",
		"Base::name references", "Base::name implementations", "Base::area references",
		"Circle references", "Circle::name references", "Circle::size references",
		"Shape references", "Shape implementations", "Shape::area references", "Shape::area implementations",
		"Sized references", "Sized::size references", "Sized::size implementations", "Sized::big references",
		"Unit references", "Unit::label references",
		"draw references",
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("lenses:\n got %q\nwant %q", got, want)
	}
}

func TestCodeLensesOfUnfinishedOrEmptySource(t *testing.T) {
	a := lensAnalyzer()
	for _, source := range []string{"", "<p>no PHP</p>", "<?php class", "<?php function", "<?php\nclass { function }"} {
		if lenses := a.CodeLenses("file:///new.php", source); len(lenses) != 0 {
			t.Errorf("%q declares nothing by name, got %+v", source, lenses)
		}
	}
}

func TestCodeLensLocationsAgreeWithFindReferencesAndImplementations(t *testing.T) {
	a := lensAnalyzer()
	const uri = "file:///shapes.php"
	for _, lens := range a.CodeLenses(uri, lensShapes) {
		got := a.CodeLensLocations(context.Background(), lens.Data, nil).Locations
		var want []protocol.Location
		if lens.Data.Implementations {
			want = a.FindImplementation(uri, lensShapes, lens.Range.Start)
		} else {
			// Find references lists the declarations too.
			declarations := a.referenceTargetOf(a.index.Lookup(lens.Data.FQN)).declarations()
			want = slices.DeleteFunc(a.FindReferences(uri, lensShapes, lens.Range.Start), func(l protocol.Location) bool {
				return slices.Contains(declarations, l)
			})
		}
		compare := func(x, y protocol.Location) int { return strings.Compare(fmt.Sprint(x), fmt.Sprint(y)) }
		slices.SortFunc(got, compare)
		slices.SortFunc(want, compare)
		if !slices.Equal(got, want) {
			t.Errorf("%+v:\n got %v\nwant %v", lens.Data, got, want)
		}
	}
}

func TestCodeLensCounts(t *testing.T) {
	a := lensAnalyzer()
	for _, c := range []struct {
		fqn             string
		implementations bool
		want            int
	}{
		{`App\Shape`, false, 3},        // implements, draw's parameter, @var
		{`App\Shape`, true, 1},         // Circle; Base is abstract
		{`App\Shape::area`, false, 2},  // in draw and on $c; no declaration counts
		{`App\Base::area`, false, 2},   // the same family
		{`App\Shape::area`, true, 1},   // Base::area, which Circle inherits
		{`App\Base::name`, true, 1},    // Circle::name
		{`App\Circle::size`, false, 0}, // never called
		{`App\Circle`, false, 1},
		{`App\draw`, false, 2},
		{`App\Unit::label`, false, 1},
	} {
		lens := lensNamed(t, a, "file:///shapes.php", lensShapes, c.fqn, c.implementations)
		if got := a.CodeLensLocations(context.Background(), lens.Data, nil).Locations; len(got) != c.want {
			t.Errorf("%s (implementations: %v): got %v, want %d", c.fqn, c.implementations, got, c.want)
		}
	}
}

func TestCodeLensLocationsOfOpenDocumentsAndMissingDeclarations(t *testing.T) {
	a := lensAnalyzer()
	draw := protocol.CodeLensData{URI: "file:///shapes.php", FQN: `App\draw`}
	edited := func(uri string) string {
		if uri == "file:///uses.php" {
			return "<?php\nnamespace App;\ndraw($c);\n"
		}
		return ""
	}
	refs := a.CodeLensLocations(context.Background(), draw, edited)
	if len(refs.Locations) != 1 || refs.Sources["file:///uses.php"] != edited("file:///uses.php") {
		t.Errorf("the editor's text is searched and returned, got %+v", refs)
	}

	for _, data := range []protocol.CodeLensData{{}, {FQN: `App\Gone`}, {FQN: `App\Gone`, Implementations: true}, {FQN: "strlen"}} {
		if got := a.CodeLensLocations(context.Background(), data, nil).Locations; len(got) != 0 {
			t.Errorf("%+v isn't declared in the project, got %v", data, got)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := a.CodeLensLocations(ctx, draw, nil).Locations; len(got) != 0 {
		t.Errorf("a cancelled lens has no locations, got %v", got)
	}
}
