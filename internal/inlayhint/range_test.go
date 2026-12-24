package inlayhint

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/config"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

// farHints gives hints far from the start and the end of the code they are
// for: signatures and argument lists spread over lines, nested in each other.
const farHints = `<?php
namespace App;

class Other {
    /**
     * @return Other
     */
    public function chain(
        int $first,
        int $second
    )
    {
        return $this
            ->pair(
                1,
                static function (
                    int $a,
                    int $b
                ) use (
                    $first
                )
                {
                    $inner = new Other();

                    return $inner;
                }
            )
            ->pair(
                $second,
                fn (
                    int $n
                ) =>
                    new Other()
            );
    }

    public function pair(int $left, $right): Other { return $this; }
}

$assigned
    = (new Other())->pair(
        2,

        $nested = new Other()
    );
foreach (
    [new Other()]
    as
    $key
    =>
    $value
) {
    $value->pair(3, "text {$value->pair(4, 5)}");
}
if ($assigned): ?>
<p>text</p>
<?php $assigned->pair(6, 7); endif;
`

func everyHintCfg() *config.InlayHintsConfig {
	cfg := allCfg()
	cfg.SuppressSingleParam = false
	cfg.SuppressNameMatch = false
	return cfg
}

func lineRange(first, last int) protocol.Range {
	return protocol.Range{Start: protocol.Position{Line: first}, End: protocol.Position{Line: last}}
}

func hintsBetween(hints []protocol.InlayHint, r protocol.Range) []protocol.InlayHint {
	var out []protocol.InlayHint
	key := func(p protocol.Position) string { return fmt.Sprintf("%09d:%09d", p.Line, p.Character) }
	for _, h := range hints {
		if key(h.Position) >= key(r.Start) && key(h.Position) < key(r.End) {
			out = append(out, h)
		}
	}
	return out
}

// checkRanges compares the hints of each range with the whole file's in it.
// The two come from separate providers, so that neither answers from what the
// other resolved.
func checkRanges(t *testing.T, uri, source string, step int, extras ...string) {
	t.Helper()
	indexed := append([]string{uri, source}, extras...)
	cfg := everyHintCfg()
	whole := setupProvider(t, indexed...).GetInlayHints(uri, source, cfg)
	if len(whole) == 0 {
		t.Fatalf("%s: no hints to compare", uri)
	}
	lines := strings.Count(source, "\n") + 1
	var ranges []protocol.Range
	// Bottom up, so that a range does not find the types above it resolved.
	for first := lines; first >= 0; first -= step {
		for _, size := range []int{1, 7, 60} {
			ranges = append(ranges, lineRange(first, first+size))
		}
	}
	for i := 0; i < len(whole); i += step {
		at := whole[i].Position
		past := protocol.Position{Line: at.Line, Character: at.Character + 1}
		ranges = append(ranges,
			protocol.Range{Start: at, End: past},
			protocol.Range{Start: protocol.Position{Line: at.Line}, End: at},
			protocol.Range{Start: past, End: whole[min(i+3, len(whole)-1)].Position},
		)
	}
	p := setupProvider(t, indexed...)
	for _, r := range ranges {
		if got, want := p.GetInlayHintsIn(uri, source, r, cfg), hintsBetween(whole, r); !slices.Equal(got, want) {
			t.Fatalf("%s %+v:\n got %+v\nwant %+v", uri, r, got, want)
		}
	}
}

func TestHintsInARangeAreTheWholeFilesHintsThere(t *testing.T) {
	for name, source := range map[string]string{
		"far":     farHints,
		"tree":    treeSource,
		"hints":   readFile(t, filepath.Join(localTestdata(), "hints.php")),
		"service": readFile(t, filepath.Join(projectRoot(), "src/Service.php")),
	} {
		t.Run(name, func(t *testing.T) {
			checkRanges(t, "file:///range/"+name+".php", source, 1)
		})
	}
}

func TestHintsInARangeOfLaravelsFiles(t *testing.T) {
	root := filepath.Join(projectRoot(), "..", "laravel", "vendor", "laravel", "framework", "src", "Illuminate")
	var extras []string
	for _, name := range []string{"Database/Query/Builder.php", "Database/Eloquent/Builder.php", "Collections/Collection.php", "Collections/Arr.php", "Support/Str.php", "Container/Container.php"} {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Skipf("testdata/laravel/vendor is missing (run `composer install --working-dir testdata/laravel`): %v", err)
		}
		extras = append(extras, "file:///vendor/"+name, string(data))
	}
	for i := 0; i < len(extras); i += 2 {
		t.Run(filepath.Base(extras[i]), func(t *testing.T) {
			t.Parallel()
			checkRanges(t, extras[i], extras[i+1], 41, extras...)
		})
	}
}

func TestHintsInARangeIncludeItsStartAndNotItsEnd(t *testing.T) {
	const uri = "file:///edges.php"
	source := "<?php\nstrlen('a'); str_repeat('b', 3);\nstr_repeat('c', 4);\n"
	p := setupProvider(t, uri, source)
	first, second := strings.Index(source, "'b'")-6, strings.Index(source, "3)")-6
	at := func(line, col int) protocol.Position { return protocol.Position{Line: line, Character: col} }
	for name, c := range map[string]struct {
		r    protocol.Range
		want []string
	}{
		"starts on a hint":        {protocol.Range{Start: at(1, first), End: at(1, second)}, []string{"string:"}},
		"starts after a hint":     {protocol.Range{Start: at(1, first+1), End: at(1, second+1)}, []string{"times:"}},
		"ends at column zero":     {protocol.Range{Start: at(1, second), End: at(2, 0)}, []string{"times:"}},
		"is empty":                {protocol.Range{Start: at(1, first), End: at(1, first)}, nil},
		"ends before it starts":   {protocol.Range{Start: at(2, 0), End: at(1, 0)}, nil},
		"ends past the line":      {protocol.Range{Start: at(1, second), End: at(1, math.MaxUint32)}, []string{"times:"}},
		"starts past the file":    {protocol.Range{Start: at(50, 0), End: at(60, 0)}, nil},
		"reaches past everything": {protocol.Range{Start: at(1, second), End: at(math.MaxInt, math.MaxInt)}, []string{"times:", "string:", "times:"}},
	} {
		t.Run(name, func(t *testing.T) {
			var got []string
			for _, h := range p.GetInlayHintsIn(uri, source, c.r, everyHintCfg()) {
				got = append(got, h.Label)
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

func TestNoHintsInARangeWhenDisabled(t *testing.T) {
	cfg := everyHintCfg()
	cfg.Enabled = false
	if got := setupProvider(t).GetInlayHintsIn("file:///tree.php", treeSource, lineRange(0, 100), cfg); len(got) != 0 {
		t.Errorf("got %v", got)
	}
}

// longSource is a file of the given number of methods, 12 lines each.
func longSource(methods int) string {
	var sb strings.Builder
	sb.WriteString("<?php\nnamespace App;\n\nclass Long {\n")
	for i := range methods {
		fmt.Fprintf(&sb, `    /** @return Long */
    public function step%d(int $left, int $right) {
        $other = new Long();
        $made = $other->step%d(1, 2);
        foreach ([$made] as $i => $each) {
            $each->step%d($i, 3);
        }
        $map = array_map(fn ($x) => new Long(), [$made]);

        return $made;
    }

`, i, (i+1)%methods, (i+2)%methods)
	}
	sb.WriteString("}\n")
	return sb.String()
}

func TestHintsInARangeDoNotCostTheWholeFile(t *testing.T) {
	const uri = "file:///long.php"
	source := longSource(100)
	p := setupProvider(t, uri, source)
	cfg := everyHintCfg()
	allocs := func(get func() []protocol.InlayHint) float64 {
		if len(get()) == 0 {
			t.Fatal("no hints")
		}
		return testing.AllocsPerRun(3, func() { get() })
	}
	whole := allocs(func() []protocol.InlayHint { return p.GetInlayHints(uri, source, cfg) })
	part := allocs(func() []protocol.InlayHint { return p.GetInlayHintsIn(uri, source, lineRange(600, 624), cfg) })
	if part > whole/10 {
		t.Errorf("24 of 1,200 lines allocate %.0f times, the whole file %.0f", part, whole)
	}
}
