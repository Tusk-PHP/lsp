package analyzer

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/framework/laravel/blade"
	"github.com/Tusk-PHP/lsp/internal/framework/livewire"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const (
	memberClassURI  = "file:///app/Counter.php"
	memberViewURI   = "file:///app/resources/views/counter.blade.php"
	memberPageURI   = "file:///app/resources/views/page.blade.php"
	memberInlineURI = "file:///app/resources/views/inline.blade.php"
)

const memberClass = `<?php
namespace App\Livewire;
class Counter extends \Livewire\Component {
    public int $count = 0;
    protected $rules = ['count' => 'min:1'];
    public function mount(int $start, int $count2 = 0) { $this->count = $start; }
    public function save() { $this->save(); $this->total; $this->heading; }
    public function updatedCount() { $this->updatedCount(); }
    #[\Livewire\Attributes\Computed]
    public function total() { return $this->total() + $this->count; }
    public function getHeadingProperty() {}
}
`

const memberView = `<b wire:click="save" wire:model="count">{{ $count }} {{ $this->save() }}</b>
<i>{{ $this->total }} {{ $this->heading }} {{ $this->total() }} {{ $other }}</i>
<livewire:counter :start="1" :count="$count" :count2="1" />
`

const memberInline = "<?php\nnew class extends \\Livewire\\Component {\n    public $size = 1;\n    protected $rules = ['size' => ''];\n    public function grow() { $this->size++; }\n};\n?>\n<b wire:model=\"size\" wire:click=\"grow\">{{ $size }}</b>\n"

// memberAnalyzer is a component with a view of its own, one in its view, and
// a page that renders the first.
func memberAnalyzer(t testing.TB) (a *Analyzer, files map[string]string, read func(string) string) {
	t.Helper()
	files = map[string]string{
		"file:///vendor/Component.php": "<?php\nnamespace Livewire;\nabstract class Component {}\n",
		memberClassURI:                 memberClass,
		memberViewURI:                  memberView,
		memberInlineURI:                memberInline,
		memberPageURI:                  "<livewire:counter :start=\"1\" :count=\"2\" />\n",
		"file:///app/Plain.php":        "<?php\nclass Plain { public $count; function f() { return $this->count; } }\n",
	}
	read = func(uri string) string { return files[uri] }
	idx := symbols.NewIndex()
	class, _ := livewire.ClassSource(memberInline)
	idx.IndexFile("file:///vendor/Component.php", files["file:///vendor/Component.php"])
	idx.IndexFile(memberClassURI, memberClass)
	idx.IndexFile("file:///app/Plain.php", files["file:///app/Plain.php"])
	idx.IndexFile(memberInlineURI, class)
	livewire.AddAllMembers(idx)
	for uri := range files {
		if strings.HasSuffix(uri, ".blade.php") {
			idx.AddTemplateFile(uri)
		}
	}
	a = NewAnalyzer(idx, nil)
	component := func(uri string) *symbols.Symbol {
		if uri == memberViewURI {
			return idx.Lookup(`App\Livewire\Counter`)
		}
		return livewire.ViewComponentClass(idx, uri)
	}
	renderers := func(uri string) []*symbols.Symbol {
		if class := component(uri); class != nil {
			return []*symbols.Symbol{class}
		}
		return nil
	}
	a.SetLivewireViews(&livewire.Views{
		Index: idx, Resolver: resolve.NewEngine(idx).Resolver, Read: read,
		Component: func(uri string) (string, bool) {
			if class := component(uri); class != nil {
				return class.FQN, true
			}
			return "", false
		},
		Renderers: renderers,
		Given:     func(uri, _ string) ([]*symbols.Symbol, bool) { return renderers(uri), false },
		Sources:   func() livewire.Sources { return livewire.Sources{ClassNamespaces: []string{`App\Livewire`}} },
	})
	a.SetViewPHP(func(uri, text string) *blade.Document {
		var vars []blade.Var
		if class := component(uri); class != nil {
			vars = []blade.Var{{Name: "this", Type: `\` + class.FQN}}
		}
		return blade.CompileWithVars(text, vars)
	})
	return a, files, read
}

// placesIn lists places as `file:line:text`.
func placesIn(files map[string]string, locs []protocol.Location) []string {
	var out []string
	for _, l := range locs {
		name := strings.TrimSuffix(strings.TrimSuffix(l.URI[strings.LastIndexByte(l.URI, '/')+1:], ".php"), ".blade")
		line := strings.Split(files[l.URI], "\n")[l.Range.Start.Line]
		out = append(out, fmt.Sprintf("%s:%d:%s", name, l.Range.Start.Line+1, line[l.Range.Start.Character:l.Range.End.Character]))
	}
	slices.Sort(out)
	return out
}

var memberPlaces = map[string][]string{
	"count": {"Counter:10:count", "Counter:4:$count", "Counter:5:count", "Counter:6:count", "Counter:8:Count", "Counter:8:Count",
		"counter:1:$count", "counter:1:count", "counter:3:$count", "counter:3:count", "page:1:count"},
	"save":    {"Counter:7:save", "Counter:7:save", "counter:1:save", "counter:1:save"},
	"total":   {"Counter:10:total", "Counter:10:total", "Counter:7:total", "counter:2:total", "counter:2:total"},
	"heading": {"Counter:11:Heading", "Counter:7:heading", "counter:2:heading"},
	"size":    {"inline:3:$size", "inline:4:size", "inline:5:size", "inline:8:$size", "inline:8:size"},
	"grow":    {"inline:5:grow", "inline:8:grow"},
}

func TestMemberReferencesRenamesAndHighlightsAgree(t *testing.T) {
	a, files, read := memberAnalyzer(t)
	inline, _ := livewire.ClassSource(memberInline)
	for _, c := range []struct {
		uri, needle string
		offset      int
		member      string
	}{
		{memberClassURI, "$count = 0", 1, "count"}, {memberClassURI, "$this->count", 8, "count"},
		{memberViewURI, `"count"`, 1, "count"}, {memberViewURI, "{{ $count", 4, "count"}, {memberPageURI, " :count", 2, "count"},
		{memberClassURI, "function save", 10, "save"}, {memberViewURI, `"save"`, 1, "save"}, {memberViewURI, "$this->save", 8, "save"},
		{memberClassURI, "function total", 10, "total"}, {memberClassURI, "$this->total;", 8, "total"}, {memberViewURI, "$this->total }}", 8, "total"},
		{memberClassURI, "$this->heading", 8, "heading"}, {memberViewURI, "$this->heading", 8, "heading"},
		{memberInlineURI, "$size = 1", 1, "size"}, {memberInlineURI, `"size"`, 1, "size"},
		{memberInlineURI, "function grow", 10, "grow"}, {memberInlineURI, `"grow"`, 1, "grow"},
	} {
		text := files[c.uri]
		pos := positionOf(t, text, c.needle)
		pos.Character += c.offset
		source := text
		if c.uri == memberInlineURI {
			source = inline
		}
		var refs References
		var edit *protocol.WorkspaceEdit
		var err error
		var marks []protocol.DocumentHighlight
		if m, ok := a.LivewireMemberAt(c.uri, text, pos); ok {
			refs = a.MemberReferences(t.Context(), m, read)
			edit, err = a.RenameMember(t.Context(), m, "$renamed", read)
			marks = a.MemberHighlights(m, text, pos)
			if p := a.PrepareMemberRename(m); p == nil || p.Placeholder != c.member {
				t.Errorf("%s: prepared %+v", c.needle, p)
			}
		} else {
			refs = a.References(t.Context(), c.uri, source, pos, read)
			edit, err = a.Rename(t.Context(), c.uri, source, pos, "renamed", read)
			marks = a.DocumentHighlights(c.uri, source, pos, read)
		}
		want := memberPlaces[c.member]
		if got := placesIn(files, refs.Locations); !slices.Equal(got, want) {
			t.Errorf("references of %q:\n got %v\nwant %v", c.needle, got, want)
		}
		if n := len(refs.Uses()); n != len(want)-1 {
			t.Errorf("%q: %d uses, want %d", c.needle, n, len(want)-1)
		}
		if err != nil || edit == nil {
			t.Errorf("rename of %q: %v %v", c.needle, edit, err)
			continue
		}
		var edited, marked, here []protocol.Location
		for uri, edits := range edit.Changes {
			for _, e := range edits {
				edited = append(edited, protocol.Location{URI: uri, Range: e.Range})
				if old, _ := textAt(files[uri], e.Range); !strings.EqualFold(strings.TrimPrefix(e.NewText, "$"), "renamed") || strings.HasPrefix(old, "$") != strings.HasPrefix(e.NewText, "$") || (old == "Count" || old == "Heading") != (e.NewText == "Renamed") {
					t.Errorf("rename of %q writes %q for %q", c.needle, e.NewText, old)
				}
			}
		}
		if got := placesIn(files, edited); !slices.Equal(got, want) {
			t.Errorf("rename of %q:\n got %v\nwant %v", c.needle, got, want)
		}
		writes := 0
		for _, h := range marks {
			marked = append(marked, protocol.Location{URI: c.uri, Range: h.Range})
			if h.Kind == protocol.DocumentHighlightKindWrite {
				writes++
			}
		}
		for _, l := range refs.Locations {
			if l.URI == c.uri {
				here = append(here, l)
			}
		}
		if got, want := placesIn(files, marked), placesIn(files, here); !slices.Equal(got, want) || writes > 1 {
			t.Errorf("highlights of %q: %v, %d writes, want %v", c.needle, got, writes, want)
		}
	}
}

func textAt(text string, r protocol.Range) (string, bool) {
	line := strings.Split(text, "\n")[r.Start.Line]
	return line[r.Start.Character:r.End.Character], true
}

func TestCodeLensCountsTheMarkup(t *testing.T) {
	a, _, read := memberAnalyzer(t)
	for method, want := range map[string]int{"save": 3, "total": 4, "getHeadingProperty": 2} {
		refs := a.CodeLensLocations(t.Context(), protocol.CodeLensData{URI: memberClassURI, FQN: `App\Livewire\Counter::` + method}, read)
		if len(refs.Locations) != want {
			t.Errorf("%s: %d references, want %d: %+v", method, len(refs.Locations), want, refs.Locations)
		}
	}
}

func TestRenamesOfAMemberThatAreRefused(t *testing.T) {
	a, files, read := memberAnalyzer(t)
	rename := func(needle, name string) error {
		pos := positionOf(t, memberClass, needle)
		_, err := a.Rename(t.Context(), memberClassURI, memberClass, pos, name, read)
		return err
	}
	for _, c := range []struct{ needle, name, why string }{
		{"$count = 0", "$other", "$count can't be renamed: `$other` is already used in the view (resources/views/counter.blade.php, line 1)"},
		{"save()", "call", "save() can't be renamed: `$wire.call` is Livewire's own (resources/views/counter.blade.php, line 1)"},
		{"getHeadingProperty", "x", "getHeadingProperty() can't be renamed: it is read as `$this->heading`: rename that instead"},
		{"total()", "1", `"1" isn't a valid PHP method name`},
	} {
		if err := rename(c.needle, c.name); err == nil || err.Error() != c.why {
			t.Errorf("%s to %s: %v", c.needle, c.name, err)
		}
	}
	// The first place that can't follow is named, whichever is read first.
	files[memberPageURI] = "<b wire:click=\"save\" x-data=\"{ save: 1 }\">"
	views := *a.livewireViews
	views.Renderers = func(string) []*symbols.Symbol { return []*symbols.Symbol{a.index.Lookup(`App\Livewire\Counter`)} }
	a.SetLivewireViews(&views)
	files[memberViewURI] = "\n" + files[memberPageURI]
	if err := rename("save()", "store"); err == nil || !strings.HasSuffix(err.Error(), "(resources/views/counter.blade.php, line 2)") {
		t.Errorf("%v", err)
	}
}

// What is named after a member is renamed with it, so its new name must be
// free too.
func TestRenameOfAMemberChecksTheNamesThatFollowIt(t *testing.T) {
	a, files, read := memberAnalyzer(t)
	class := strings.Replace(memberClass, "    public function save()", `    public string $title = '';
    public function updatedTaken() {}
    public function getUsedProperty() {}
    public function save()`, 1)
	files[memberClassURI] = class
	a.index.IndexFile(memberClassURI, class)
	livewire.AddAllMembers(a.index)
	for _, c := range []struct{ needle, name, why string }{
		{"$count = 0", "$title", `$count can't be renamed: App\Livewire\Counter::$title is already declared`},
		{"$count = 0", "$taken", `$count can't be renamed: App\Livewire\Counter::updatedTaken() is already declared`},
		{"total()", "title", `total() can't be renamed: App\Livewire\Counter::$title is already declared`},
		{"total()", "save", `total() can't be renamed: App\Livewire\Counter::save() is already declared`},
		{"heading;", "used", `$heading can't be renamed: App\Livewire\Counter::$used is already declared`},
		{"$count = 0", "$free", ""},
		{"total()", "free", ""},
		{"heading;", "free", ""},
	} {
		edit, err := a.Rename(t.Context(), memberClassURI, class, positionOf(t, class, c.needle), c.name, read)
		if c.why == "" && (err != nil || edit == nil) || c.why != "" && (edit != nil || err == nil || err.Error() != c.why) {
			t.Errorf("%s to %s: got %v, %v, want %q", c.needle, c.name, edit, err, c.why)
		}
	}
}

func TestRenamingAParameterOfMount(t *testing.T) {
	a, files, read := memberAnalyzer(t)
	edits := func(needle, name string) map[string][]string {
		edit, err := a.Rename(t.Context(), memberClassURI, memberClass, positionOf(t, memberClass, needle), name, read)
		if err != nil || edit == nil {
			t.Fatal(edit, err)
		}
		out := map[string][]string{}
		for uri, es := range edit.Changes {
			for _, e := range es {
				old, _ := textAt(files[uri], e.Range)
				out[uri] = append(out[uri], old+">"+e.NewText)
			}
		}
		return out
	}
	got := edits("$start,", "$firstOne")
	if !slices.Equal(got[memberPageURI], []string{"start>first-one"}) || !slices.Equal(got[memberViewURI], []string{"start>first-one"}) || len(got[memberClassURI]) != 2 {
		t.Errorf("$start: %v", got)
	}
	files[memberPageURI], files[memberViewURI] = "", "<p>start</p>"
	if got := edits("$start,", "$first"); len(got) != 1 {
		t.Errorf("where no tag gives it: %v", got)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	mount := a.index.Lookup(`App\Livewire\Counter::mount`)
	if got := a.mountedParameterEdits(ctx, mount, "$start", "$x", read); got != nil {
		t.Errorf("once cancelled: %v", got)
	}
}

func TestMembersOfNoComponent(t *testing.T) {
	a, files, read := memberAnalyzer(t)
	at := func(uri, needle string, offset int) (ViewMember, bool) {
		pos := positionOf(t, files[uri], needle)
		pos.Character += offset
		return a.LivewireMemberAt(uri, files[uri], pos)
	}
	for _, c := range []struct {
		uri, needle string
		offset      int
	}{
		{memberClassURI, "$count = 0", 1}, {memberInlineURI, "$size = 1", 1}, {memberViewURI, "$other", 1}, {memberViewURI, "<i>", 1}, {memberViewURI, "{{ $this", 5}, {memberViewURI, " }} {{", 1},
	} {
		if m, ok := at(c.uri, c.needle, c.offset); ok {
			t.Errorf("%s: %+v", c.needle, m)
		}
	}
	plain := files["file:///app/Plain.php"]
	if locs := a.FindAllReferences("file:///app/Plain.php", plain, positionOf(t, plain, "$count"), read); len(locs) != 2 {
		t.Errorf("a class that is no component: %+v", locs)
	}
	// A functional Volt component's members are declared by no class.
	generated := *a.index.Lookup(`App\Livewire\Counter::save`)
	generated.Source = symbols.SourceGenerated
	if p := a.PrepareMemberRename(ViewMember{Symbol: &generated}); p != nil {
		t.Errorf("prepared %+v", p)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	m, _ := at(memberViewURI, `"save"`, 1)
	if edit, err := a.RenameMember(ctx, m, "x", read); edit != nil || err != nil {
		t.Errorf("once cancelled: %v %v", edit, err)
	}
	a.livewireViews = nil
	if _, ok := at(memberViewURI, `"save"`, 1); ok {
		t.Error("without Livewire")
	}
}
