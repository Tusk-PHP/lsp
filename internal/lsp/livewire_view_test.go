package lsp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// Livewire's own classes, as the tests need them: the base component and the
// property and method attributes.
var livewireVendor = map[string]string{
	"vendor/composer/installed.json": `{"packages": [{"name": "livewire/livewire", "install-path": "../livewire/livewire", "autoload": {"psr-4": {"Livewire\\": "src/"}}}]}`,
	"vendor/livewire/livewire/src/Component.php": `<?php
namespace Livewire;

abstract class Component
{
    protected $__id;
    public function skipRender() {}
}
`,
	"vendor/livewire/livewire/src/Attributes/Computed.php":  "<?php\nnamespace Livewire\\Attributes;\n#[\\Attribute]\nclass Computed {}\n",
	"vendor/livewire/livewire/src/Attributes/Locked.php":    "<?php\nnamespace Livewire\\Attributes;\n#[\\Attribute]\nclass Locked {}\n",
	"vendor/livewire/livewire/src/Attributes/Url.php":       "<?php\nnamespace Livewire\\Attributes;\n#[\\Attribute]\nclass Url {}\n",
	"vendor/livewire/livewire/src/Attributes/Reactive.php":  "<?php\nnamespace Livewire\\Attributes;\n#[\\Attribute]\nclass Reactive {}\n",
	"vendor/livewire/livewire/src/Attributes/Modelable.php": "<?php\nnamespace Livewire\\Attributes;\n#[\\Attribute]\nclass Modelable {}\n",
}

const livewirePost = `<?php
namespace App\Models;

class Post
{
    public string $title = '';
}
`

// livewireComment is a Livewire 3 class component whose render() names its
// view and passes it data.
const livewireComment = `<?php
namespace App\Livewire\Comments;

use App\Models\Post;
use Livewire\Attributes\Computed;
use Livewire\Attributes\Locked;
use Livewire\Attributes\Modelable;
use Livewire\Attributes\Reactive;
use Livewire\Attributes\Url;
use Livewire\Component;

class CommentSection extends Component
{
    public Post $commentable;

    #[Locked]
    public int $postId = 0;

    #[Url]
    public string $search = '';

    #[Reactive]
    public array $filters = [];

    #[Modelable]
    public ?string $draft = null;

    public static int $instances = 0;

    protected string $secret = '';

    public function isClosed(): bool
    {
        return false;
    }

    #[Computed]
    public function decisionOptions(): array
    {
        return [];
    }

    public function getHeadingProperty(): string
    {
        return '';
    }

    public function render()
    {
        return view('livewire.comments.comment-section', ['total' => 3])->with('label', 'Comments');
    }
}
`

const livewireCommentView = `<div>
    @if ($this->isClosed())
        <p>{{ count($this->decisionOptions) }} {{ $this->heading }}</p>
    @endif
    <h2>{{ $commentable->title }} {{ $search }} {{ $postId }} {{ $draft }}</h2>
    <span>{{ $total }} {{ $label }}</span>
    {{ $filters }} {{ $s }}
</div>
`

// livewireCounter has no render(): Livewire renders the view its name gives.
const livewireCounter = `<?php
namespace App\Livewire;

use Livewire\Component;

class Counter extends Component
{
    public int $count = 0;

    public function increment(): void
    {
        $this->count++;
    }
}
`

const livewireCounterView = `<div>
    <span>{{ $count }}</span>
    <button>{{ $this->increment() }}</button>
</div>
`

// livewireApp starts a server on a Laravel app with Livewire and files, and
// opens the views given.
func livewireApp(t *testing.T, files map[string]string, open ...string) (*lspHarness, string) {
	t.Helper()
	root := t.TempDir()
	all := map[string]string{
		"artisan":             "",
		"composer.json":       `{"require": {"laravel/framework": "^11.0", "livewire/livewire": "^3.0"}, "autoload": {"psr-4": {"App\\": "app/"}}}`,
		"app/Models/Post.php": livewirePost,
	}
	for rel, text := range livewireVendor {
		all[rel] = text
	}
	for rel, text := range files {
		all[rel] = text
	}
	for rel, text := range all {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	h := newHarness(t)
	h.readResponse(h.send("initialize", map[string]interface{}{"rootUri": symbols.PathToURI(root), "capabilities": map[string]interface{}{}, "processId": nil}))
	h.notify("initialized", map[string]interface{}{})
	// Startup publishes open documents again: a view opened before that is over
	// gets a publish the test could take for a later change's.
	h.await("indexing", h.server.mainFolder().settled)
	// Computed properties are added once the vendor classes are indexed too.
	h.await("reading the components", h.server.mainFolder().modelsAnalyzed)
	for _, rel := range open {
		h.notify("textDocument/didOpen", map[string]interface{}{
			"textDocument": map[string]interface{}{"uri": livewireURI(root, rel), "languageId": "blade", "version": 1, "text": all[rel]},
		})
	}
	return h, root
}

func livewireURI(root, rel string) string {
	return symbols.PathToURI(filepath.Join(root, filepath.FromSlash(rel)))
}

func livewireHover(t *testing.T, h *lspHarness, uri, text, needle string, offset int) string {
	t.Helper()
	var out struct{ Contents struct{ Value string } }
	request(t, h, "textDocument/hover", uri, posOf(t, text, needle, offset), nil, &out)
	return out.Contents.Value
}

func livewireDefinition(t *testing.T, h *lspHarness, uri, text, needle string, offset int) []testLocation {
	t.Helper()
	var locs []testLocation
	resp := h.readResponse(h.send("textDocument/definition", map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": uri}, "position": posOf(t, text, needle, offset),
	}))
	raw, _ := json.Marshal(resp["result"])
	if len(raw) > 0 && raw[0] == '{' {
		var one testLocation
		_ = json.Unmarshal(raw, &one)
		return []testLocation{one}
	}
	_ = json.Unmarshal(raw, &locs)
	return locs
}

func livewireCompletion(t *testing.T, h *lspHarness, uri, text, needle string, offset int) []struct{ Label, Detail, SortText string } {
	t.Helper()
	var items []struct{ Label, Detail, SortText string }
	var list struct {
		Items []struct{ Label, Detail, SortText string }
	}
	resp := h.readResponse(h.send("textDocument/completion", map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": uri}, "position": posOf(t, text, needle, offset),
	}))
	raw, _ := json.Marshal(resp["result"])
	if len(raw) > 0 && raw[0] == '{' {
		_ = json.Unmarshal(raw, &list)
		return list.Items
	}
	_ = json.Unmarshal(raw, &items)
	return items
}

func labels(items []struct{ Label, Detail, SortText string }) map[string]string {
	out := map[string]string{}
	for _, it := range items {
		out[it.Label] = it.Detail
	}
	return out
}

// livewireDiagnostics waits for the diagnostics published for uri and
// returns their codes and messages.
func livewireDiagnostics(t *testing.T, h *lspHarness, uri string) []string {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if out := publishedNext(h, uri); len(out) > 0 {
			return out
		}
	}
	t.Fatalf("no diagnostics published for %s", uri)
	return nil
}

// publishedNext reads the next diagnostics published for uri, none included.
func publishedNext(h *lspHarness, uri string) []string {
	for {
		msg := h.readNotification("textDocument/publishDiagnostics", 8*time.Second)
		raw, _ := json.Marshal(msg["params"])
		var params struct {
			URI         string
			Diagnostics []struct{ Code, Message string }
		}
		_ = json.Unmarshal(raw, &params)
		if params.URI != uri {
			continue
		}
		out := []string{}
		for _, d := range params.Diagnostics {
			out = append(out, d.Code+": "+d.Message)
		}
		return out
	}
}

func TestLivewireViewOfARenderMethod(t *testing.T) {
	t.Parallel()
	view := "resources/views/livewire/comments/comment-section.blade.php"
	h, root := livewireApp(t, map[string]string{
		"app/Livewire/Comments/CommentSection.php": livewireComment,
		view: livewireCommentView,
	}, view)
	defer h.close()
	uri := livewireURI(root, view)
	text := livewireCommentView

	// $this is the component: its methods, computed properties and the
	// Livewire 2 style `getXProperty()` computed properties.
	if v := livewireHover(t, h, uri, text, "$this->isClosed", 2); !strings.Contains(v, "CommentSection $this") {
		t.Errorf("$this should be the component: %q", v)
	}
	if v := livewireHover(t, h, uri, text, "isClosed()", 2); !strings.Contains(v, "bool") {
		t.Errorf("hover on $this->isClosed(): %q", v)
	}
	if v := livewireHover(t, h, uri, text, "decisionOptions)", 2); !strings.Contains(v, "array") {
		t.Errorf("hover on a #[Computed] property: %q", v)
	}
	if v := livewireHover(t, h, uri, text, "heading }}", 2); !strings.Contains(v, "string") {
		t.Errorf("hover on a getHeadingProperty() computed property: %q", v)
	}
	componentURI := livewireURI(root, "app/Livewire/Comments/CommentSection.php")
	if locs := livewireDefinition(t, h, uri, text, "decisionOptions)", 2); len(locs) != 1 || locs[0].URI != componentURI || locs[0].Range.Start.Line != 37 {
		t.Errorf("definition of a #[Computed] property should be its method, got %+v", locs)
	}
	if locs := livewireDefinition(t, h, uri, text, "isClosed()", 2); len(locs) != 1 || locs[0].URI != componentURI || locs[0].Range.Start.Line != 31 {
		t.Errorf("definition of $this->isClosed(), got %+v", locs)
	}

	// Public properties are the view's variables, typed from their
	// declarations, whatever Livewire attribute they carry.
	for needle, want := range map[string]string{
		"$commentable": "Post", "$search": "string", "$postId": "int", "$filters": "array", "$draft": "string",
		"$total": "int", "$label": "string",
	} {
		if v := livewireHover(t, h, uri, text, needle, 2); !strings.Contains(v, want) {
			t.Errorf("hover on %s: want %s, got %q", needle, want, v)
		}
	}
	if v := livewireHover(t, h, uri, text, "->title", 3); !strings.Contains(v, "string") {
		t.Errorf("a property's members: %q", v)
	}
	if locs := livewireDefinition(t, h, uri, text, "$search", 2); len(locs) != 1 || locs[0].URI != componentURI || locs[0].Range.Start.Line != 19 {
		t.Errorf("definition of a public property used as a variable, got %+v", locs)
	}

	// `$` completion lists the public properties first; static and
	// protected ones aren't the view's.
	items := livewireCompletion(t, h, uri, text, "$s }}", 2)
	got := labels(items)
	if got["$search"] != "string" {
		t.Errorf("$ completion should list $search as a string, got %v", got)
	}
	for _, unwanted := range []string{"$secret", "$instances"} {
		if _, ok := got[unwanted]; ok {
			t.Errorf("$ completion shouldn't list %s", unwanted)
		}
	}
	if !hasFirst(items, "$search") {
		t.Errorf("$search should be listed first, got %+v", items)
	}

	// Member completion on $this.
	members := labels(livewireCompletion(t, h, uri, text, "$this->isClosed", len("$this->")))
	for _, want := range []string{"isClosed", "decisionOptions", "heading", "search"} {
		if _, ok := members[want]; !ok {
			t.Errorf("$this-> completion should list %s, got %v", want, members)
		}
	}
}

func TestLivewireViewByConvention(t *testing.T) {
	t.Parallel()
	view := "resources/views/livewire/counter.blade.php"
	h, root := livewireApp(t, map[string]string{
		"app/Livewire/Counter.php": livewireCounter,
		view:                       livewireCounterView,
	}, view)
	defer h.close()
	uri := livewireURI(root, view)
	if v := livewireHover(t, h, uri, livewireCounterView, "$count", 2); !strings.Contains(v, "int") {
		t.Errorf("$count should be the component's int property: %q", v)
	}
	if v := livewireHover(t, h, uri, livewireCounterView, "increment()", 2); !strings.Contains(v, "void") {
		t.Errorf("$this->increment() should be the component's method: %q", v)
	}
}

func TestLivewireViewOfACustomClassNamespaceAndViewPath(t *testing.T) {
	t.Parallel()
	view := "resources/views/wire/admin/show-posts.blade.php"
	component := strings.NewReplacer(`namespace App\Livewire;`, `namespace App\Http\Wire\Admin;`, "class Counter", "class ShowPosts").Replace(livewireCounter)
	h, root := livewireApp(t, map[string]string{
		"config/livewire.php":               "<?php\n\nreturn [\n    'class_namespace' => 'App\\\\Http\\\\Wire',\n    'view_path' => resource_path('views/wire'),\n];\n",
		"app/Http/Wire/Admin/ShowPosts.php": component,
		view:                                livewireCounterView,
		"resources/views/livewire/counter.blade.php": livewireCounterView,
		"app/Livewire/Counter.php":                   livewireCounter,
	}, view)
	defer h.close()
	uri := livewireURI(root, view)
	if v := livewireHover(t, h, uri, livewireCounterView, "$count", 2); !strings.Contains(v, "int") {
		t.Errorf("$count should be ShowPosts's property: %q", v)
	}
	if v := livewireHover(t, h, uri, livewireCounterView, "$this", 2); !strings.Contains(v, "ShowPosts $this") {
		t.Errorf("$this should be ShowPosts: %q", v)
	}
}

const livewireSingleFile = `<?php

use App\Models\Post;
use Livewire\Attributes\Computed;
use Livewire\Component;

new class extends Component {
    public Post $post;

    public int $count = 0;

    public function increment(): void
    {
        $this->count++;
    }

    #[Computed]
    public function doubled(): int
    {
        return $this->count * 2;
    }
};
?>

<div>
    <h1>{{ $post->title }}</h1>
    <span>{{ $count }} {{ $this->doubled }}</span>
    <button>{{ $this->increment() }}</button>
</div>
`

const livewireMultiFileClass = `<?php

use Livewire\Component;

new class extends Component {
    public bool $open = false;

    public function toggle(): void
    {
        $this->open = ! $this->open;
    }
};
`

const livewireMultiFileView = `<div>
    {{ $open ? 'on' : 'off' }} {{ $this->toggle() }}
</div>
`

const livewire4Config = "<?php\n\nreturn [\n    'component_locations' => [\n        resource_path('views/components'),\n        resource_path('views/livewire'),\n    ],\n];\n"

func TestLivewire4SingleAndMultiFileComponents(t *testing.T) {
	t.Parallel()
	single := "resources/views/components/⚡counter.blade.php"
	multi := "resources/views/components/⚡toggle/toggle.blade.php"
	h, root := livewireApp(t, map[string]string{
		"config/livewire.php": livewire4Config,
		single:                livewireSingleFile,
		"resources/views/components/⚡toggle/toggle.php": livewireMultiFileClass,
		multi: livewireMultiFileView,
	}, single, multi)
	defer h.close()

	uri := livewireURI(root, single)
	if v := livewireHover(t, h, uri, livewireSingleFile, "$count }}", 2); !strings.Contains(v, "int") {
		t.Errorf("a single-file component's property: %q", v)
	}
	if v := livewireHover(t, h, uri, livewireSingleFile, "->title", 3); !strings.Contains(v, "string") {
		t.Errorf("a single-file component's property, through its imports: %q", v)
	}
	if v := livewireHover(t, h, uri, livewireSingleFile, "doubled }}", 2); !strings.Contains(v, "int") {
		t.Errorf("a single-file component's #[Computed] property: %q", v)
	}
	if locs := livewireDefinition(t, h, uri, livewireSingleFile, "increment() }}", 2); len(locs) != 1 || locs[0].URI != uri || locs[0].Range.Start.Line != 11 || locs[0].Range.Start.Character != strings.Index(strings.Split(livewireSingleFile, "\n")[11], "increment") {
		t.Errorf("definition of a single-file component's method should be in the file, got %+v", locs)
	}

	var edit struct {
		Changes map[string][]struct {
			Range struct{ Start struct{ Line, Character int } }
		}
	}
	request(t, h, "textDocument/rename", uri, posOf(t, livewireSingleFile, "increment() }}", 2), map[string]interface{}{"newName": "raise"}, &edit)
	for _, e := range edit.Changes[uri] {
		if line := strings.Split(livewireSingleFile, "\n")[e.Range.Start.Line]; !strings.HasPrefix(line[e.Range.Start.Character:], "increment") {
			t.Errorf("a rename from the view rewrites %q", line[e.Range.Start.Character:])
		}
	}
	if len(edit.Changes[uri]) != 2 {
		t.Errorf("a rename from the view: %+v", edit)
	}

	uri = livewireURI(root, multi)
	if v := livewireHover(t, h, uri, livewireMultiFileView, "$open", 2); !strings.Contains(v, "bool") {
		t.Errorf("a multi-file component's property: %q", v)
	}
	classURI := livewireURI(root, "resources/views/components/⚡toggle/toggle.php")
	if locs := livewireDefinition(t, h, uri, livewireMultiFileView, "toggle()", 2); len(locs) != 1 || locs[0].URI != classURI || locs[0].Range.Start.Line != 7 {
		t.Errorf("definition of a multi-file component's method should be its class file, got %+v", locs)
	}
}

func TestLivewire4ClassComponentRender(t *testing.T) {
	t.Parallel()
	view := "resources/views/livewire/comments/comment-section.blade.php"
	h, root := livewireApp(t, map[string]string{
		"config/livewire.php":                      livewire4Config,
		"app/Livewire/Comments/CommentSection.php": livewireComment,
		view: livewireCommentView,
	}, view)
	defer h.close()
	uri := livewireURI(root, view)
	if v := livewireHover(t, h, uri, livewireCommentView, "$search", 2); !strings.Contains(v, "string") {
		t.Errorf("$search: %q", v)
	}
	if v := livewireHover(t, h, uri, livewireCommentView, "decisionOptions)", 2); !strings.Contains(v, "array") {
		t.Errorf("#[Computed] property: %q", v)
	}
}

// Neither the public properties nor the computed properties of a component
// are reported in its view. The component is final, so a member it doesn't
// have on `$this` would be.
func TestLivewireViewReportsNoPropertyAsUndefined(t *testing.T) {
	t.Parallel()
	view := "resources/views/wire/counter.blade.php"
	text := livewireCounterView + "{{ $this->doubled }} {{ $this->tripled }} {{ \\App\\Missing::class }}\n"
	component := strings.NewReplacer(
		"class Counter", "final class Counter",
		"    public function increment", "    #[\\Livewire\\Attributes\\Computed]\n    public function doubled(): int { return 2; }\n\n    public function increment",
	).Replace(livewireCounter)
	h, root := livewireApp(t, map[string]string{
		"config/livewire.php":      "<?php\n\nreturn [\n    'view_path' => resource_path('views/wire'),\n];\n",
		"app/Livewire/Counter.php": component,
		view:                       text,
	}, view)
	defer h.close()
	var got []string
	for _, d := range livewireDiagnostics(t, h, livewireURI(root, view)) {
		if strings.HasPrefix(d, "undefined-variable") || strings.HasPrefix(d, "unknown-") {
			got = append(got, d)
		}
	}
	sort.Strings(got)
	if len(got) != 2 || !strings.HasPrefix(got[0], "unknown-class") || !strings.Contains(got[1], "Unknown member 'tripled'") {
		t.Errorf("want only $this->tripled and App\\Missing reported, got %q", got)
	}
}

// Editing a component or a single-file component updates what its view
// knows: the link and the computed properties are kept per file.
func TestLivewireViewFollowsEdits(t *testing.T) {
	t.Parallel()
	single := "resources/views/components/⚡counter.blade.php"
	view := "resources/views/livewire/comments/comment-section.blade.php"
	h, root := livewireApp(t, map[string]string{
		"config/livewire.php": livewire4Config,
		single:                livewireSingleFile,
		"app/Livewire/Comments/CommentSection.php": livewireComment,
		view: livewireCommentView,
	}, single, view)
	defer h.close()

	change := func(uri, text string, version int) {
		h.notify("textDocument/didChange", map[string]interface{}{
			"textDocument":   map[string]interface{}{"uri": uri, "version": version},
			"contentChanges": []map[string]interface{}{{"text": text}},
		})
		time.Sleep(300 * time.Millisecond)
	}

	uri := livewireURI(root, single)
	edited := strings.Replace(livewireSingleFile, "public int $count = 0;", "public string $count = '';", 1)
	change(uri, edited, 2)
	if v := livewireHover(t, h, uri, edited, "$count }}", 2); !strings.Contains(v, "string") {
		t.Errorf("an edited single-file component's property: %q", v)
	}
	plain := "<div>{{ $count }}</div>\n"
	change(uri, plain, 3)
	if v := livewireHover(t, h, uri, plain, "$count", 2); strings.Contains(v, "string") {
		t.Errorf("a view that no longer declares a component: %q", v)
	}

	componentURI := livewireURI(root, "app/Livewire/Comments/CommentSection.php")
	h.notify("textDocument/didOpen", map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": componentURI, "languageId": "php", "version": 1, "text": livewireComment},
	})
	component := strings.Replace(livewireComment, "public function decisionOptions(): array", "public function decisionOptions(): string", 1)
	change(componentURI, component, 2)
	viewURI := livewireURI(root, view)
	if v := livewireHover(t, h, viewURI, livewireCommentView, "decisionOptions)", 2); !strings.Contains(v, "string") {
		t.Errorf("an edited computed property: %q", v)
	}
}
