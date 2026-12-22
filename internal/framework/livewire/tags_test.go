package livewire

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestCompletionOfComponentNames(t *testing.T) {
	_, v := app(t)
	for _, tt := range []struct {
		view     string
		want     []string
		replaced string
	}{
		{`<livewire:men‸`, []string{"menu"}, "men"},
		{`<livewire:me‸nu />`, []string{"menu"}, "menu"},
		{"<div>\n<livewire:comments.‸\n</div>", []string{"comments.comment-section"}, "comments."},
		{`<livewire:pages::‸ />`, []string{"pages::settings.profile"}, "pages::"},
		{`<livewire:menu></livewire:me‸nu>`, []string{"menu"}, "menu"},
		{`@livewire('men‸')`, []string{"menu"}, "men"},
		{`@livewire('men‸`, []string{"menu"}, "men"},
		{`@livewire("me‸nu", ['a' => 1])`, []string{"menu"}, "menu"},
		{`<livewire:dynamic-component component="men‸" />`, []string{"menu"}, "men"},
		{`<livewire:is is='‸menu' />`, nil, "menu"},
		{`<livewire:nothing‸ />`, []string{}, "nothing"},
	} {
		src, pos := cursor(t, tt.view)
		found, ok := v.CompletionsAt(viewURI, src, pos)
		if !ok {
			t.Errorf("%s: no answer", tt.view)
			continue
		}
		var labels []string
		for _, item := range found.Items {
			labels = append(labels, item.Label)
		}
		line := strings.Split(src, "\n")[found.Range.Start.Line]
		if got := line[found.Range.Start.Character:found.Range.End.Character]; got != tt.replaced {
			t.Errorf("%s: replaces %q, want %q", tt.view, got, tt.replaced)
		}
		if tt.want == nil && len(labels) < 10 || tt.want != nil && !slices.Equal(labels, tt.want) && len(labels)+len(tt.want) > 0 {
			t.Errorf("%s: %q, want %q", tt.view, labels, tt.want)
		}
	}
	for _, view := range []string{
		`<live‸wire:menu />`, `<div‸>`, `<livewire:slot na‸me="x">`, `@livewire($me‸nu)`, `@livewire('menu', ['a‸' => 1])`,
		`{{-- <livewire:me‸nu /> --}}`, `<livewire:dynamic-component :component="$me‸nu" />`, `<x-menu component="me‸nu" />`, `<livewire:menu component="me‸nu" />`,
	} {
		src, pos := cursor(t, view)
		if found, ok := v.CompletionsAt(viewURI, src, pos); ok {
			t.Errorf("%s: answered with %+v", view, found)
		}
	}
	src, pos := cursor(t, `<livewire:me‸nu />`)
	bare := *v
	bare.Sources = nil
	if _, ok := bare.CompletionsAt(viewURI, src, pos); ok {
		t.Error("answered without sources")
	}
	if _, ok := bare.TargetAt(viewURI, src, pos); ok {
		t.Error("found a target without sources")
	}
}

func TestCompletionOfAComponentsAttributes(t *testing.T) {
	_, v := app(t)
	all := []string{`:commentable="$1"`, `:open-all="$1"`, `:owner-id="$1"`, `sort-by="$1"`, `:per_page="$1"`}
	bound := []string{`:commentable="$1"`, `:open-all="$1"`, `:owner-id="$1"`, `:sort-by="$1"`, `:per_page="$1"`}
	for _, tt := range []struct {
		view, replaced string
		want           []string
	}{
		{`<livewire:comments.comment-section ‸ />`, "", all},
		{`<livewire:comments.comment-section ‸`, "", all},
		{"<livewire:comments.comment-section\n    ‸\n/>", "", all},
		{`<livewire:comments.comment-section so‸ />`, "so", all},
		{`<livewire:comments.comment-section :‸ />`, ":", bound},
		{`<livewire:comments.comment-section :op‸ />`, ":op", bound},
		{`<livewire:comments.comment-section :$commentable openAll="1" ‸ sort-by="x" :per_page="3" />`, "", []string{`:owner-id="$1"`}},
		{`<livewire:comments.comment-section :open‸-all="true" />`, ":open-all", []string{":commentable", ":open-all", ":owner-id", ":sort-by", ":per_page"}},
		{`<livewire:is component="menu" ‸ />`, "", []string{`size="$1"`}},
		{`<livewire:menu ‸ />`, "", []string{`size="$1"`}},
	} {
		src, pos := cursor(t, tt.view)
		found, ok := v.CompletionsAt(viewURI, src, pos)
		var got []string
		for _, item := range found.Items {
			got = append(got, item.Insert)
			if item.Snippet != strings.Contains(item.Insert, "$1") {
				t.Errorf("%s: %+v", tt.view, item)
			}
		}
		line := strings.Split(src, "\n")[found.Range.Start.Line]
		if replaced := line[found.Range.Start.Character:found.Range.End.Character]; !ok || !slices.Equal(got, tt.want) || replaced != tt.replaced {
			t.Errorf("%s: %q over %q, %v\nwant %q over %q", tt.view, got, replaced, ok, tt.want, tt.replaced)
		}
	}
	src, pos := cursor(t, `<livewire:comments.comment-section w‸ />`)
	found, _ := v.CompletionsAt(viewURI, src, pos)
	if !slices.ContainsFunc(found.Items, func(i Item) bool { return i.Label == "wire:model" }) || !slices.ContainsFunc(found.Items, func(i Item) bool { return i.Label == "sort-by" }) {
		t.Errorf("wire: attributes too: %+v", found.Items)
	}
	src, pos = cursor(t, `<livewire:comments.comment-section :co‸ />`)
	found, _ = v.CompletionsAt(viewURI, src, pos)
	if post := found.Items[0]; post.Symbol == nil || post.Symbol.Name != "$commentable" {
		t.Errorf("a property carries its symbol: %+v", post)
	}
	if open := found.Items[1]; open.Symbol != nil || open.Detail != "bool = false" {
		t.Errorf("a parameter of mount alone: %+v", open)
	}
	for _, view := range []string{
		`<livewire:missing ‸ />`, `<livewire:dynamic-component :component="$name" ‸ />`, `<livewire:menu /> ‸`, `<livewire:menu>‸</livewire:menu>`,
		`<livewire:menu /‸>`, `<livewire:menu size="x"‸ />`, `<livewire:menu size="‸" />`, `<x-menu ‸ />`, `<div ‸>`, `<livewire:menu @click‸ />`, `<livewire:menu <p ‸`,
	} {
		src, pos := cursor(t, view)
		if found, ok := v.CompletionsAt(viewURI, src, pos); ok {
			t.Errorf("%s: answered with %+v", view, found)
		}
	}
}

// `wire:model` on a child binds a property of the component the view is of.
func TestWireModelOnAChildIsTheParents(t *testing.T) {
	_, v := app(t)
	src, pos := cursor(t, `<livewire:menu wire:model.live="‸" />`)
	found, ok := v.CompletionsAt(viewURI, src, pos)
	if !ok || !slices.ContainsFunc(found.Items, func(i Item) bool { return i.Label == "sortBy" }) {
		t.Errorf("got %+v, %v", found.Items, ok)
	}
}

func TestComponentTargets(t *testing.T) {
	root, v := app(t)
	for _, tt := range []struct{ view, over, declared, doc string }{
		{`<livewire:comments.comment‸-section :post="$p" />`, "comments.comment-section", "app/Livewire/Comments/CommentSection.php", `App\Livewire\Comments\CommentSection`},
		{`<livewire:comments.comment-section‸ />`, "comments.comment-section", "app/Livewire/Comments/CommentSection.php", "View `resources/views/livewire/comments/comment-section.blade.php`"},
		{`<livewire:comments.comment-section‸ />`, "comments.comment-section", "app/Livewire/Comments/CommentSection.php", "- `open-all` bool = `false`"},
		{`<livewire:men‸u></livewire:menu>`, "menu", "resources/views/components/⚡menu.blade.php", "View `resources/views/components/⚡menu.blade.php`"},
		{`<livewire:menu></livewire:men‸u>`, "menu", "resources/views/components/⚡menu.blade.php", "- `size` string"},
		{`<livewire:upload‸ />`, "upload", "resources/views/components/⚡upload/upload.php", "View `resources/views/components/⚡upload/upload.blade.php`"},
		{`<livewire:users‸ />`, "users", "app/Livewire/Users/Index.php", "Livewire component `users`"},
		{`@livewire('men‸u', ['size' => 'x'])`, "menu", "resources/views/components/⚡menu.blade.php", "Livewire component `menu`"},
		{"@livewire(\n  'men‸u'\n)", "menu", "resources/views/components/⚡menu.blade.php", "menu"},
		{`<livewire:is component="men‸u" />`, "menu", "resources/views/components/⚡menu.blade.php", "menu"},
		{`<livewire:comments.comment-section open-al‸l="1" />`, "open-all", "app/Livewire/Comments/CommentSection.php", "bool $openAll = false"},
		{`<livewire:comments.comment-section :openA‸ll="1" />`, ":openAll", "app/Livewire/Comments/CommentSection.php", "bool $openAll = false"},
		{`<livewire:comments.comment-section :owner-i‸d="1" />`, ":owner-id", "app/Livewire/HasOwner.php", "int $ownerId"},
	} {
		src, pos := cursor(t, tt.view)
		got, ok := v.TargetAt(viewURI, src, pos)
		if !ok || got.Declared == nil {
			t.Errorf("%s: %+v, %v", tt.view, got, ok)
			continue
		}
		if want := symbols.PathToURI(filepath.Join(root, filepath.FromSlash(tt.declared))); got.Declared.URI != want {
			t.Errorf("%s: declared in %s", tt.view, got.Declared.URI)
		}
		line := strings.Split(src, "\n")[got.Range.Start.Line]
		if over := line[got.Range.Start.Character:got.Range.End.Character]; over != tt.over {
			t.Errorf("%s: over %q", tt.view, over)
		}
		if !strings.Contains(got.Doc, tt.doc) {
			t.Errorf("%s: %q isn't in %q", tt.view, tt.doc, got.Doc)
		}
	}
	src, pos := cursor(t, `<livewire:comments.comment-section :comment‸able="$p" />`)
	if got, ok := v.TargetAt(viewURI, src, pos); !ok || got.Symbol == nil || got.Symbol.Name != "$commentable" {
		t.Errorf("a property: %+v", got)
	}
	for _, view := range []string{
		`<livewire:miss‸ing />`, `<livewire:is />‸`, `<livewire:i‸s />`, `<livewire:styl‸es />`, `<livewire:menu ‸ />`, `<livewire:menu cla‸ss="x" />`, `<livewire:missing si‸ze="x" />`, `@livewire('miss‸ing')`, `@livewire($na‸me)`,
	} {
		src, pos := cursor(t, view)
		if got, ok := v.TargetAt(viewURI, src, pos); ok {
			t.Errorf("%s: %+v", view, got)
		}
	}
	if _, ok := (*Views)(nil).ComponentTarget("menu"); ok {
		t.Error("no Livewire, no target")
	}
}

func missing(v *Views, src string) []string {
	var out []string
	for _, d := range v.Diagnose("file:///app/resources/views/welcome.blade.php", src) {
		out = append(out, fmt.Sprintf("%s: %s: %s", d.Code, src[d.Span.Start:d.Span.End], d.Message))
	}
	return out
}

func TestUnknownComponents(t *testing.T) {
	root, v := app(t)
	v.Component = func(string) (string, bool) { return "", false }
	got := missing(v, `<livewire:conter /> <livewire:menu /> @livewire('uplod', ['a' => 1]) <livewire:menuu></livewire:menuu>`)
	want := []string{
		"unknown-component: conter: Livewire component `conter` not found",
		"unknown-component: uplod: Livewire component `uplod` not found",
		"unknown-component: menuu: Livewire component `menuu` not found",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
	for _, view := range []string{
		`<livewire:styles /> <livewire:scripts /> <livewire:slot name="x"></livewire:slot> <livewire:slot:footer></livewire:slot:footer>`,
		`<livewire:dynamic-component :is="$name" /> <livewire:is component="x" />`,
		`<livewire:gone />`,              // registered, with a class that isn't indexed
		`<livewire:plain />`,             // a view is there, whatever it holds
		`<livewire:helper />`,            // so is a class
		`<livewire:pages::nothing />`,    // a package's
		`<livewire:users.{{ $name }} />`, // built by Blade
		`<livewire:conter{{ $name }} />`,
		`{{-- <livewire:conter /> --}} @verbatim <livewire:conter /> @endverbatim`,
		`@livewire($name) @livewire('a'.$b) @livewire("x.$b") @livewire(\App\Livewire\Conter::class) @livewire('App\Livewire\Conter') @livewire`,
		`<x-conter />`,
	} {
		if got := missing(v, view); len(got) != 0 {
			t.Errorf("%s: %q", view, got)
		}
	}
	// The same name is looked for once, and reported each time.
	if got := missing(v, strings.Repeat(`<livewire:conter />`, 3)); len(got) != 3 {
		t.Errorf("repeated: %q", got)
	}
	// A file written since the index was built.
	write(t, root, map[string]string{
		"app/Livewire/Fresh.php":                         "<?php",
		"app/Livewire/Posts/Index.php":                   "<?php",
		"resources/views/components/⚡late/late.php":      "<?php",
		"resources/views/components/sub/⚡soon.blade.php": "",
	})
	if got := missing(v, `<livewire:fresh /> <livewire:posts /> <livewire:late /> <livewire:sub.soon />`); len(got) != 0 {
		t.Errorf("not indexed yet: %q", got)
	}
}

func TestUnknownComponentsStayQuietWhenUnsure(t *testing.T) {
	const view = `<livewire:conter />`
	for name, change := range map[string]func(v *Views, s *Sources){
		"no sources":            func(v *Views, _ *Sources) { v.Sources = nil },
		"incomplete sources":    func(_ *Views, s *Sources) { s.Complete = false },
		"an odd class location": func(_ *Views, s *Sources) { s.ClassNamespaces = append(s.ClassNamespaces, `Domain\Livewire`) },
		"an unindexed project":  func(v *Views, _ *Sources) { v.Index = symbols.NewIndex() },
		"another Livewire": func(v *Views, _ *Sources) {
			for _, uri := range v.Index.GetAllFileURIs() {
				if strings.HasSuffix(uri, "Finder.php") {
					v.Index.RemoveFile(uri)
				}
			}
		},
		"Volt": func(v *Views, _ *Sources) {
			v.Index.IndexFile("file:///volt.php", "<?php\nnamespace Livewire\\Volt;\nabstract class Component extends \\Livewire\\Component {}\n")
		},
	} {
		_, v := app(t)
		s := v.Sources()
		v.Sources = func() Sources { return s }
		if len(missing(v, view)) != 1 {
			t.Fatal("not reported to begin with")
		}
		change(v, &s)
		if got := missing(v, view); len(got) != 0 {
			t.Errorf("%s: %q", name, got)
		}
	}
	// Livewire 3 names its components as Livewire 4 does.
	_, v := app(t)
	for _, uri := range v.Index.GetAllFileURIs() {
		if strings.HasSuffix(uri, "Finder.php") {
			v.Index.RemoveFile(uri)
		}
	}
	v.Index.IndexFile("file:///registry.php", "<?php\nnamespace Livewire\\Mechanisms;\nclass ComponentRegistry {}\n")
	if len(missing(v, view)) != 1 {
		t.Error("Livewire 3 isn't checked")
	}
}

// The files looked for before saying a component is missing are bounded.
func TestUnknownComponentsAreBounded(t *testing.T) {
	_, v := app(t)
	var view strings.Builder
	for i := range 3 * maxMissing {
		fmt.Fprintf(&view, "<livewire:gone-%d />", i)
	}
	if got := missing(v, view.String()); len(got) != maxMissing {
		t.Errorf("%d reported", len(got))
	}
}

// Livewire's own source, when it is installed, resolves the names the tests
// above use.
func TestInstalledLivewireIsKnown(t *testing.T) {
	const finder = "../../../testdata/laravel/vendor/livewire/livewire/src/Finder/Finder.php"
	src, err := os.ReadFile(finder)
	if err != nil {
		t.Skip("testdata/laravel/vendor isn't installed")
	}
	idx := symbols.NewIndex()
	idx.IndexFile("file:///Finder.php", string(src))
	if idx.Lookup(finderClass) == nil {
		t.Errorf("%s isn't what marks Livewire 4", finderClass)
	}
}
