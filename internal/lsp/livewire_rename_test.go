package lsp

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

type testEdit struct {
	Range   testRange
	NewText string
}

// applyEdits is text with edits applied, their columns counted in UTF-16
// units. Edits that overlap fail the test.
func applyEdits(t *testing.T, text string, edits []testEdit) string {
	t.Helper()
	lines := strings.SplitAfter(text, "\n")
	offset := func(line, character int) int {
		n := 0
		for _, l := range lines[:line] {
			n += len(l)
		}
		return n + len(string(utf16.Decode(utf16.Encode([]rune(lines[line]))[:character])))
	}
	type span struct {
		start, end int
		text       string
	}
	var spans []span
	for _, e := range edits {
		spans = append(spans, span{offset(e.Range.Start.Line, e.Range.Start.Character), offset(e.Range.End.Line, e.Range.End.Character), e.NewText})
	}
	slices.SortFunc(spans, func(a, b span) int { return b.start - a.start })
	for i, s := range spans {
		if i > 0 && s.end > spans[i-1].start {
			t.Fatalf("edits overlap: %+v", edits)
		}
		text = text[:s.start] + s.text + text[s.end:]
	}
	return text
}

// renamed asks to rename what needle is at in the file rel, and returns the
// files the edits change, by path, as they are after them; or the refusal.
func renamed(t *testing.T, h *lspHarness, root string, files map[string]string, rel, needle string, offset int, name string) (map[string]string, string) {
	t.Helper()
	resp := h.readResponse(h.send("textDocument/rename", map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": livewireURI(root, rel)}, "position": utf16Pos(t, files[rel], needle, offset), "newName": name,
	}))
	if refusal, ok := resp["error"].(map[string]interface{}); ok {
		return nil, refusal["message"].(string)
	}
	raw, _ := json.Marshal(resp["result"])
	var edit struct{ Changes map[string][]testEdit }
	if err := json.Unmarshal(raw, &edit); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for uri, edits := range edit.Changes {
		path, err := symbols.URIToPath(uri)
		if err != nil {
			t.Fatal(err)
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			t.Fatal(err)
		}
		rel = filepath.ToSlash(rel)
		out[rel] = applyEdits(t, files[rel], edits)
	}
	return out, ""
}

// renameMembers are what the class of each component below declares.
const renameMembers = `    public int $count = 0;

    protected $rules = ['count' => 'required'];

    public function save(int $by = 1): void
    {
        $this->count += $by;
        $this->validateOnly('count');
    }

    public function updatedCount(): void
    {
        $this->save();
    }
`

const renameMarkup = `<form wire:submit="save" wire:target="save, count">
    <i>é𝄞</i> <input wire:model.live="count"> <b wire:click="save(count)">{{ $count }}</b>
    <a x-data="{ n: $wire.entangle('count') }" @click="$wire.save(n); $wire.set('count', 1)">{{ $this->count }}</a>
    @if ($count) {{ $this->save() }} @endif
    @error('count') {{ $message }} @enderror
    @foreach ([1] as $save) {{ $save }} @endforeach
</form>
`

// renamedAll replaces the whole words of text the renames give.
func renamedAll(text string, pairs ...string) string {
	return strings.NewReplacer(pairs...).Replace(text)
}

func TestLivewireRenameReachesTheMarkup(t *testing.T) {
	t.Parallel()
	const class = "app/Livewire/Counter.php"
	const view = "resources/views/livewire/counter.blade.php"
	const sfc = "resources/views/components/⚡single.blade.php"
	const mfc = "resources/views/components/⚡multi/multi.php"
	const mfcView = "resources/views/components/⚡multi/multi.blade.php"
	const page = "resources/views/page.blade.php"
	files := map[string]string{
		"config/livewire.php": livewire4Config,
		class:                 "<?php\nnamespace App\\Livewire;\n\nuse Livewire\\Component;\n\nclass Counter extends Component\n{\n" + renameMembers + "}\n",
		view:                  renameMarkup,
		sfc:                   "<?php\n\nuse Livewire\\Component;\n\nnew class extends Component {\n" + renameMembers + "};\n?>\n" + renameMarkup,
		mfc:                   "<?php\n\nuse Livewire\\Component;\n\nnew class extends Component {\n" + renameMembers + "};\n",
		mfcView:               renameMarkup,
		page:                  "<livewire:counter :count=\"1\" />\n@livewire('counter', ['count' => 2])\n<livewire:single :count=\"1\" />\n<livewire:multi count=\"1\" />\n",
	}
	h, root := livewireApp(t, files, class, view, sfc, mfc, mfcView)
	defer h.close()

	count := func(text string) string {
		return renamedAll(text, "$count", "$totalSum", "->count", "->totalSum", "'count'", "'totalSum'", `"count"`, `"totalSum"`, "(count)", "(totalSum)", ", count", ", totalSum", "updatedCount", "updatedTotalSum")
	}
	save := func(text string) string {
		return renamedAll(text, "$save", "$save", "save", "store")
	}
	tags := strings.Split(files[page], "\n")
	pageAfter := map[string]string{
		class: "<livewire:counter :total-sum=\"1\" />\n@livewire('counter', ['totalSum' => 2])\n" + strings.Join(tags[2:], "\n"),
		sfc:   strings.Join(tags[:2], "\n") + "\n<livewire:single :total-sum=\"1\" />\n" + strings.Join(tags[3:], "\n"),
		mfc:   strings.Join(tags[:3], "\n") + "\n<livewire:multi total-sum=\"1\" />\n",
	}
	for _, c := range []struct{ class, view string }{{class, view}, {sfc, sfc}, {mfc, mfcView}} {
		for _, r := range []struct {
			from, needle string
			offset       int
			name         string
			after        func(string) string
		}{
			{c.class, "$count = 0", 1, "$totalSum", count},
			{c.class, "->count +=", 3, "totalSum", count},
			{c.view, `wire:model.live="count`, len(`wire:model.live="c`), "totalSum", count},
			{c.view, "{ n: $wire", len("{ n: $wire.entangle('"), "totalSum", count},
			{c.view, "@if ($count", 6, "totalSum", count},
			{c.view, "{{ $this->count", len("{{ $this->"), "totalSum", count},
			{c.class, "function save", 10, "store", save},
			{c.view, `wire:submit="save`, len(`wire:submit="s`), "store", save},
			{c.view, "@if ($count) {{ $this->save", len("@if ($count) {{ $this->"), "store", save},
		} {
			got, refusal := renamed(t, h, root, files, r.from, r.needle, r.offset, r.name)
			want := map[string]string{c.class: r.after(files[c.class]), c.view: r.after(files[c.view])}
			if r.name != "store" {
				want[page] = pageAfter[c.class]
			}
			if refusal != "" || len(got) != len(want) {
				t.Errorf("%s: %q: %d files, %q; want %d", r.from, r.needle, len(got), refusal, len(want))
			}
			for rel, text := range want {
				if got[rel] != text {
					t.Errorf("%s: rename of %q: %s is\n%s\nwant\n%s", r.from, r.needle, rel, got[rel], text)
				}
			}
		}
	}
}

// utf16Pos is posOf with its columns in UTF-16 units.
func utf16Pos(t *testing.T, text, needle string, offset int) map[string]interface{} {
	t.Helper()
	pos := posOf(t, text, needle, offset)
	line := strings.Split(text, "\n")[pos["line"].(int)]
	pos["character"] = len(utf16.Encode([]rune(line[:pos["character"].(int)])))
	return pos
}

func TestLivewireRenameAcrossComponents(t *testing.T) {
	t.Parallel()
	const dir = "app/Livewire/"
	const views = "resources/views/"
	component := func(name, body string) string {
		return "<?php\nnamespace App\\Livewire;\n\nclass " + name + " extends \\Livewire\\Component\n{\n" + body + "\n}\n"
	}
	files := map[string]string{
		"config/livewire.php":                             livewire4Config,
		"vendor/livewire/livewire/src/Form.php":           "<?php\nnamespace Livewire;\nabstract class Form { public function reset(...$properties) {} }\n",
		"vendor/livewire/livewire/src/Volt/Component.php": "<?php\nnamespace Livewire\\Volt;\nabstract class Component extends \\Livewire\\Component {}\n",
		dir + "Sorts.php":                                 "<?php\nnamespace App\\Livewire;\n\ntrait Sorts\n{\n    public string $sort = '';\n    public function sortBy(string $by): void { $this->sort = $by; }\n}\n",
		dir + "PostForm.php":                              "<?php\nnamespace App\\Livewire;\n\nclass PostForm extends \\Livewire\\Form\n{\n    public string $title = '';\n}\n",
		dir + "Posts.php":                                 component("Posts", "    use Sorts;\n    public PostForm $form;\n    public int $size = 0;\n    public string $open = '';\n    public function mount(int $perPage = 10): void { $this->size = $perPage; }\n    #[\\Livewire\\Attributes\\Computed]\n    public function rows(): array { return []; }\n    public function clear(): void { $this->form->reset('title'); $this->rows; }"),
		dir + "Users.php":                                 component("Users", "    use Sorts;"),
		dir + "One.php":                                   component("One", "    public int $n = 0;\n    public int $own = 0;\n    public function render() { return view('livewire.both'); }"),
		dir + "Two.php":                                   component("Two", "    public int $n = 0;\n    public function render() { return view('livewire.both'); }"),
		views + "livewire/posts.blade.php":                "<b wire:click=\"sortBy('é'), clear\">{{ $sort }}</b>\n@include('livewire.part')\n@include('livewire.told', ['size' => $size])\n<input wire:model=\"form.title\"> {{ $form->title }} {{ count($this->rows) }}\n<p x-data=\"{ open: 1 }\"><i wire:click=\"clear(open)\"></i></p>\n",
		views + "livewire/users.blade.php":                "<b wire:click=\"sortBy('x')\">{{ $sort }}</b>\n",
		views + "livewire/part.blade.php":                 "<i wire:model=\"size\">{{ $size }}</i>\n",
		views + "livewire/told.blade.php":                 "<i>{{ $size }}</i>\n",
		views + "livewire/both.blade.php":                 "<i wire:model=\"n\">{{ $own }}</i>\n",
		views + "page.blade.php":                          "é <livewire:posts :per-page=\"5\" /> @livewire('posts', ['perPage' => 5])\n",
		views + "livewire/volt.blade.php":                 voltRenamePage,
	}
	posts, part := views+"livewire/posts.blade.php", views+"livewire/part.blade.php"
	h, root := livewireApp(t, files, posts, part, dir+"Sorts.php", dir+"PostForm.php", dir+"Posts.php", dir+"One.php", views+"livewire/volt.blade.php")
	defer h.close()
	time.Sleep(200 * time.Millisecond)

	for _, c := range []struct {
		from, needle string
		offset       int
		name         string
		// changed are the files, each with the words that change in it.
		changed map[string][]string
		refusal string
	}{
		{from: dir + "Sorts.php", needle: "function sortBy", offset: 10, name: "orderBy", changed: map[string][]string{
			dir + "Sorts.php": {"sortBy", "orderBy"}, posts: {"sortBy", "orderBy"}, views + "livewire/users.blade.php": {"sortBy", "orderBy"},
		}},
		{from: posts, needle: "{{ $sort", offset: 4, name: "order", changed: map[string][]string{
			dir + "Sorts.php": {"$sort", "$order", ">sort", ">order"}, posts: {"$sort", "$order"}, views + "livewire/users.blade.php": {"$sort", "$order"},
		}},
		// A partial uses the property, unless what includes it passes another.
		{from: part, needle: `"size`, offset: 2, name: "length", changed: map[string][]string{
			dir + "Posts.php": {"$size", "$length", ">size", ">length"}, part: {"size", "length"}, posts: {"=> $size", "=> $length"},
		}},
		{from: dir + "PostForm.php", needle: "$title", offset: 1, name: "name", changed: map[string][]string{
			dir + "PostForm.php": {"$title", "$name"}, dir + "Posts.php": {"'title'", "'name'"}, posts: {"title", "name"},
		}},
		{from: dir + "Posts.php", needle: "function rows", offset: 10, name: "lines", changed: map[string][]string{
			dir + "Posts.php": {"rows", "lines"}, posts: {"rows", "lines"},
		}},
		{from: dir + "Posts.php", needle: "$perPage =", offset: 2, name: "$pageSize", changed: map[string][]string{
			dir + "Posts.php": {"$perPage", "$pageSize"}, views + "page.blade.php": {"per-page", "page-size", "perPage", "pageSize"},
		}},
		{from: dir + "One.php", needle: "$n =", offset: 1, name: "m", refusal: "$n can't be renamed: another component renders this view, and its own member of that name is used there (resources/views/livewire/both.blade.php, line 1)"},
		{from: dir + "One.php", needle: "$own", offset: 1, name: "mine", changed: map[string][]string{
			dir + "One.php": {"$own", "$mine"}, views + "livewire/both.blade.php": {"$own", "$mine"},
		}},
		{from: dir + "Posts.php", needle: "$open", offset: 1, name: "shut", refusal: "$open can't be renamed: `open` may be the one Alpine defines around it (resources/views/livewire/posts.blade.php, line 5)"},
		// No class declares what Volt's functions make.
		{from: views + "livewire/volt.blade.php", needle: `"count`, offset: 2, name: "total"},
		{from: views + "livewire/volt.blade.php", needle: `"add`, offset: 2, name: "more"},
	} {
		got, refusal := renamed(t, h, root, files, c.from, c.needle, c.offset, c.name)
		if refusal != c.refusal || len(got) != len(c.changed) {
			t.Errorf("%s to %s: %d files, %q; want %d, %q", c.needle, c.name, len(got), refusal, len(c.changed), c.refusal)
		}
		for rel, words := range c.changed {
			if want := renamedAll(files[rel], words...); got[rel] != want {
				t.Errorf("%s to %s: %s is\n%s\nwant\n%s", c.needle, c.name, rel, got[rel], want)
			}
		}
	}

	// HTML names nothing.
	var nothing []testLocation
	request(t, h, "textDocument/references", livewireURI(root, posts), posOf(t, files[posts], "<input", 2), nil, &nothing)
	if got, refusal := renamed(t, h, root, files, posts, "<input", 2, "x"); len(got) != 0 || refusal != "" || len(nothing) != 0 {
		t.Errorf("a tag's name: %v %q %+v", got, refusal, nothing)
	}

	var volt []testLocation
	page := views + "livewire/volt.blade.php"
	request(t, h, "textDocument/references", livewireURI(root, page), posOf(t, files[page], "{{ $count", 4), nil, &volt)
	if got := lineTexts(files[page], volt, livewireURI(root, page)); !slices.Contains(got, `12:$count`) || !slices.Contains(got, "12:count") {
		t.Errorf("references of a functional component's property: %v", got)
	}

	// An open view is read as it is typed, not as it was saved.
	files[part] = "<i>é𝄞 {{ $size }}</i>\n\n<b wire:model=\"size\">\n"
	h.notify("textDocument/didChange", map[string]interface{}{
		"textDocument":   map[string]interface{}{"uri": livewireURI(root, part), "version": 2},
		"contentChanges": []map[string]interface{}{{"text": files[part]}},
	})
	got, refusal := renamed(t, h, root, files, dir+"Posts.php", "$size", 1, "length")
	if want := renamedAll(files[part], "size", "length"); refusal != "" || got[part] != want {
		t.Errorf("an unsaved view: %q\n%s\nwant\n%s", refusal, got[part], want)
	}

	uri := livewireURI(root, part)
	var prepared struct {
		Range       testRange
		Placeholder string
	}
	request(t, h, "textDocument/prepareRename", uri, utf16Pos(t, files[part], "$size", 1), nil, &prepared)
	if prepared.Placeholder != "size" || prepared.Range.Start.Character != len("<i>é𝄞 {{ ")-len("é𝄞")+3 {
		t.Errorf("prepareRename: %+v", prepared)
	}
	var marks []testLocation
	request(t, h, "textDocument/documentHighlight", uri, utf16Pos(t, files[part], "$size", 1), nil, &marks)
	var refs, uses []testLocation
	request(t, h, "textDocument/references", uri, utf16Pos(t, files[part], "$size", 1), map[string]interface{}{"context": map[string]interface{}{"includeDeclaration": true}}, &refs)
	request(t, h, "textDocument/references", uri, utf16Pos(t, files[part], "$size", 1), map[string]interface{}{"context": map[string]interface{}{"includeDeclaration": false}}, &uses)
	if len(marks) != 2 || len(refs) != 5 || len(uses) != 4 {
		t.Errorf("%d highlights, %d references, %d uses: %+v", len(marks), len(refs), len(uses), refs)
	}
}

const voltRenamePage = `<?php

use function Livewire\Volt\{state};

state(['count' => 0]);
$add = function (int $by): void {
    $this->count += $by;
};

?>

<b wire:click="add(2)" wire:model="count">{{ $count }}</b>
`
