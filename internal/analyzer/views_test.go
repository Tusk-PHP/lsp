package analyzer

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/framework/laravel/blade"
	"github.com/Tusk-PHP/lsp/internal/framework/livewire"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const (
	classViewURI  = "file:///views/counter.blade.php"
	classViewBase = "<?php\nnamespace App;\nclass Base { public function log(string $line) {} }\n"
	classViewText = `<?php
use App\Base;

new class extends Base {
    public int $count = 0;

    public function raise(int $by): int
    {
        $this->count += $by;
        return $this->count;
    }

    public function twice(): void
    {
        $this->raise(by: 2);
        $this->log('twice');
    }
};
?>
<p title="{{ Base::class }}">{{ $this->raise(1) }} {{ $this->count }}</p>
`
)

// classViewAnalyzer indexes a view that declares a class, and Base, which
// the class extends. The view's virtual PHP types `$this` as that class.
func classViewAnalyzer(t *testing.T) (a *Analyzer, class string, read func(string) string) {
	t.Helper()
	class, ok := livewire.ClassSource(classViewText)
	if !ok {
		t.Fatal("the view declares no class")
	}
	a, _ = setupRenameAnalyzer(map[string]string{"file:///Base.php": classViewBase, classViewURI: class})
	a.index.AddTemplateFile(classViewURI)
	a.SetViewPHP(func(uri, text string) *blade.Document {
		var this string
		for _, sym := range a.index.GetFileSymbols(uri) {
			if sym.Kind == symbols.KindClass {
				this = sym.FQN
			}
		}
		return blade.CompileWithVars(text, []blade.Var{{Name: "this", Type: `\` + this}})
	})
	return a, class, func(uri string) string {
		return map[string]string{"file:///Base.php": classViewBase, classViewURI: classViewText}[uri]
	}
}

func rangeTexts(text string, ranges []protocol.Range) []string {
	lines := strings.Split(text, "\n")
	var out []string
	for _, r := range ranges {
		out = append(out, fmt.Sprintf("%02d:%s", r.Start.Line+1, lines[r.Start.Line][r.Start.Character:r.End.Character]))
	}
	slices.Sort(out)
	return out
}

func TestReferencesInAViewThatDeclaresAClass(t *testing.T) {
	a, class, read := classViewAnalyzer(t)
	doc := a.compileView(classViewURI, classViewText, false)
	raise := []string{"07:raise", "15:raise", "20:raise"}
	count := []string{"05:$count", "09:count", "10:count", "20:count"}
	base := []string{"02:Base", "04:Base", "20:Base"}
	for _, c := range []struct {
		source, needle string
		want           []string
	}{
		{class, "raise(int", raise}, {class, "raise(by", raise}, {doc.PHP, "raise(1", raise},
		{class, "count += ", count}, {doc.PHP, "count );", count},
		{class, "Base {", base}, {doc.PHP, "Base::class", base},
	} {
		pos := positionOf(t, c.source, c.needle)
		// Answers are places in the source the request is made on: the
		// class's are the view's, and the virtual PHP's map back to it.
		inView := func(rng protocol.Range) protocol.Range {
			if c.source == class {
				return rng
			}
			sl, sc, el, ec, ok := doc.TemplateRange(rng.Start.Line, rng.Start.Character, rng.End.Line, rng.End.Character)
			if !ok {
				t.Errorf("%q: %v has no place in the view", c.needle, rng)
			}
			return protocol.Range{Start: protocol.Position{Line: sl, Character: sc}, End: protocol.Position{Line: el, Character: ec}}
		}
		refs := a.References(t.Context(), classViewURI, c.source, pos, read)
		var found, uses, marks, edits []protocol.Range
		for _, l := range refs.Locations {
			if l.URI == classViewURI {
				found = append(found, inView(l.Range))
			}
		}
		for _, l := range refs.Uses() {
			if l.URI == classViewURI {
				uses = append(uses, inView(l.Range))
			}
		}
		writes := 0
		for _, h := range a.DocumentHighlights(classViewURI, c.source, pos, read) {
			marks = append(marks, inView(h.Range))
			if h.Kind == protocol.DocumentHighlightKindWrite {
				writes++
			}
		}
		edit, err := a.Rename(t.Context(), classViewURI, c.source, pos, "renamed", read)
		if err != nil || edit == nil {
			t.Fatalf("rename of %q: %v, %v", c.needle, edit, err)
		}
		for _, e := range edit.Changes[classViewURI] {
			edits = append(edits, inView(e.Range))
		}
		for what, got := range map[string][]protocol.Range{"references": found, "highlights": marks, "rename": edits} {
			if got := rangeTexts(classViewText, got); !slices.Equal(got, c.want) {
				t.Errorf("%s of %q: %v, want %v", what, c.needle, got, c.want)
			}
		}
		wantUses, wantWrites := c.want[1:], 1
		if c.want[0] == base[0] {
			wantUses, wantWrites = c.want, 0 // declared in another file
		}
		if got := rangeTexts(classViewText, uses); !slices.Equal(got, wantUses) || writes != wantWrites {
			t.Errorf("uses of %q: %v and %d declarations, want %v and %d", c.needle, got, writes, wantUses, wantWrites)
		}
		if _, ok := refs.Sources[classViewURI]; ok {
			t.Errorf("%q: the class was taken for all the view's text", c.needle)
		}
	}
}

func TestReferencesReachAClassInAView(t *testing.T) {
	a, _, read := classViewAnalyzer(t)
	var got []protocol.Range
	for _, l := range a.FindAllReferences("file:///Base.php", classViewBase, positionOf(t, classViewBase, "log("), read) {
		if l.URI == classViewURI {
			got = append(got, l.Range)
		}
	}
	if got := rangeTexts(classViewText, got); !slices.Equal(got, []string{"16:log"}) {
		t.Errorf("uses of an inherited method in the view: %v", got)
	}
}

func TestRenamingAParameterInAViewsClass(t *testing.T) {
	a, class, read := classViewAnalyzer(t)
	edit, err := a.Rename(t.Context(), classViewURI, class, positionOf(t, class, "$by)"), "step", read)
	if err != nil || edit == nil {
		t.Fatal(edit, err)
	}
	var got []protocol.Range
	for _, e := range edit.Changes[classViewURI] {
		got = append(got, e.Range)
	}
	if got := rangeTexts(classViewText, got); !slices.Equal(got, []string{"07:$by", "09:$by", "15:by"}) {
		t.Errorf("edits: %v", got)
	}
	// An inherited method's parameter, renamed where it is declared.
	named := strings.Replace(classViewText, "log('twice')", "log(line: 'twice')", 1)
	block, _ := livewire.ClassSource(named)
	a.index.IndexFile(classViewURI, block)
	edit, err = a.Rename(t.Context(), "file:///Base.php", classViewBase, positionOf(t, classViewBase, "$line"), "text", func(uri string) string {
		if uri == classViewURI {
			return named
		}
		return read(uri)
	})
	if err != nil || edit == nil || len(edit.Changes[classViewURI]) != 1 {
		t.Errorf("a named argument in the view: %+v, %v", edit, err)
	}
}

func TestCallHierarchyOfAViewsClass(t *testing.T) {
	a, class, read := classViewAnalyzer(t)
	calls := func(needle string) (in, out string) {
		items := a.PrepareCallHierarchy(classViewURI, class, positionOf(t, class, needle))
		if len(items) != 1 {
			t.Fatalf("%q: %+v", needle, items)
		}
		incoming, _ := a.IncomingCalls(t.Context(), items[0], read)
		for _, c := range incoming {
			in += c.From.Name + fmt.Sprint(rangeTexts(classViewText, c.FromRanges))
		}
		for _, c := range a.OutgoingCalls(items[0], read) {
			out += c.To.Name + fmt.Sprint(rangeTexts(classViewText, c.FromRanges))
		}
		return in, out
	}
	if in, out := calls("raise(int"); in != "twice[15:raise]counter.blade.php[20:raise]" || out != "" {
		t.Errorf("raise: incoming %q, outgoing %q", in, out)
	}
	if in, out := calls("twice()"); in != "" || out != "raise[15:raise]log[16:log]" {
		t.Errorf("twice: incoming %q, outgoing %q", in, out)
	}
}

func TestReferencesLeaveOutThePHPMadeForAView(t *testing.T) {
	const gate = "<?php\nnamespace Illuminate\\Contracts\\Auth\\Access;\ninterface Gate {}\n"
	const view = "@can('edit')\n{{ \\Illuminate\\Contracts\\Auth\\Access\\Gate::class }}\n@endcan\n"
	a, _ := setupRenameAnalyzer(map[string]string{"file:///Gate.php": gate})
	a.index.AddTemplateFile("file:///views/edit.blade.php")
	locs := a.FindAllReferences("file:///Gate.php", gate, positionOf(t, gate, "Gate {"), func(uri string) string {
		return map[string]string{"file:///Gate.php": gate, "file:///views/edit.blade.php": view}[uri]
	})
	if len(locs) != 2 || locs[1].Range.Start.Line != 1 {
		t.Errorf("references = %+v, want the declaration and the one the view writes", locs)
	}
}

// While a view is edited the index may still hold a place its text no longer
// has.
func TestLocationsAViewNoLongerHasAreDropped(t *testing.T) {
	a, _, read := classViewAnalyzer(t)
	req := a.templateRequest(classViewURI, a.compileView(classViewURI, classViewText, false).PHP, read)
	gone := protocol.Range{Start: protocol.Position{Line: 90}, End: protocol.Position{Line: 90, Character: 4}}
	other := protocol.Location{URI: "file:///Base.php", Range: gone}
	if got := req.inSource([]protocol.Location{{URI: classViewURI, Range: gone}, other}); !slices.Equal(got, []protocol.Location{other}) {
		t.Errorf("got %+v", got)
	}
}
