package lsp

import (
	"maps"
	"strings"
	"testing"
)

// voltVendor adds Volt to the packages of livewireVendor.
var voltVendor = map[string]string{
	"vendor/composer/installed.json":                                                     `{"packages": [{"name": "livewire/livewire", "install-path": "../livewire/livewire", "autoload": {"psr-4": {"Livewire\\": "src/"}}}, {"name": "livewire/volt", "install-path": "../livewire/volt", "autoload": {"psr-4": {"Livewire\\Volt\\": "src/"}, "files": ["functions.php"]}}]}`,
	"vendor/livewire/livewire/src/Attributes/On.php":                                     "<?php\nnamespace Livewire\\Attributes;\n#[\\Attribute]\nclass On { public function __construct(public $event) {} }\n",
	"vendor/livewire/livewire/src/WithFileUploads.php":                                   "<?php\nnamespace Livewire;\ntrait WithFileUploads {}\n",
	"vendor/livewire/livewire/src/Features/SupportFileUploads/TemporaryUploadedFile.php": "<?php\nnamespace Livewire\\Features\\SupportFileUploads;\nclass TemporaryUploadedFile { public function temporaryUrl() {} }\n",
	"vendor/livewire/volt/src/Component.php":                                             "<?php\nnamespace Livewire\\Volt;\nabstract class Component extends \\Livewire\\Component {}\n",
	"vendor/livewire/volt/functions.php":                                                 "<?php\nnamespace Livewire\\Volt;\nfunction state(mixed ...$properties) {}\nfunction computed(\\Closure $closure) {}\nfunction with(mixed ...$data): void {}\nfunction on(\\Closure|array|string ...$listeners): void {}\n",
}

const voltEditor = `<?php

namespace App\Livewire;

use Livewire\Attributes\On;
use Livewire\Component;

class Editor extends Component
{
    public function save(): void
    {
        /* é */ $this->dispatch('post-saved')->to(Listing::class);
        $this->dispatch('post-saved');
    }

    #[On('post-gone')]
    public function gone(): void {}
}
`

const voltListing = `<?php

namespace App\Livewire;

use Livewire\Attributes\On;

class Listing extends \Livewire\Component
{
    #[On('post-saved')]
    public function refresh(): void {}
}
`

const voltPage = `<?php

use App\Models\Post;
use function Livewire\Volt\{state, computed, with, on};

state(['count' => 0, 'post' => fn () => new Post])->locked();
$add = function (int $by): void {
    $this->count += $by;
    $this->dispatch('post-gone');
};
$latest = computed(fn (): Post => new Post);
with(['shown' => fn () => new Post]);
on(['post-saved' => fn () => $this->add(1)]);

?>

<div @post-saved.window="open = true">
    <button wire:click="add(2)">{{ $count }} {{ $this->latest->title }} {{ $shown->title }}</button>
    <button @click="$dispatch('post-saved')">é</button>
</div>
`

// Events navigate between classes, views and Volt components; a Volt
// component written with functions answers as a single-file one does.
func TestLivewireEventsAndVolt(t *testing.T) {
	t.Parallel()
	const editor, listing, page = "app/Livewire/Editor.php", "app/Livewire/Listing.php", "resources/views/livewire/page.blade.php"
	const photo = "resources/views/livewire/photo.blade.php"
	const photoText = "<?php\nnew class extends Livewire\\Volt\\Component {\n    use Livewire\\WithFileUploads;\n    public $photo;\n    public function go() { $this->dispatch('post-gone'); }\n};\n?>\n<div><input type=\"file\" wire:model=\"photo\"><img src=\"{{ $photo->temporaryUrl() }}\"></div>\n"
	files := maps.Clone(voltVendor)
	maps.Copy(files, map[string]string{editor: voltEditor, listing: voltListing, page: voltPage, photo: photoText})
	h, root := livewireApp(t, files, editor, page, photo)
	defer h.close()
	uri := func(rel string) string { return livewireURI(root, rel) }
	awaitDiagnostics(t, h, uri(page)) // nothing here is a mistake
	places := func(locs []testLocation) string {
		var out []string
		for _, l := range locs {
			out = append(out, strings.TrimPrefix(l.URI, uri(""))+":"+itoa(l.Range.Start.Line+1))
		}
		return strings.ReplaceAll(strings.Join(out, " "), "/resources/views/livewire/", "")
	}

	for _, tt := range []struct {
		uri, text, needle, want string
		offset                  int
	}{
		{editor, voltEditor, "post-saved')->to", "/app/Livewire/Listing.php:9", 2},
		{editor, voltEditor, "post-saved');", "/app/Livewire/Listing.php:9 page.blade.php:13 page.blade.php:17", 2},
		{editor, voltEditor, "post-gone", "page.blade.php:9 photo.blade.php:5", 2},
		{page, voltPage, "post-gone", "/app/Livewire/Editor.php:16", 2},
		{page, voltPage, "post-saved' =>", "/app/Livewire/Editor.php:13 page.blade.php:19", 2},
		{page, voltPage, "post-saved.window", "/app/Livewire/Editor.php:13 page.blade.php:19", 2},
		{page, voltPage, "add(2)", "page.blade.php:7", 1},
		{page, voltPage, "add(1)", "page.blade.php:7", 1},
		{page, voltPage, "count +=", "page.blade.php:6", 1},
	} {
		if got := strings.ReplaceAll(places(livewireDefinition(t, h, uri(tt.uri), tt.text, tt.needle, tt.offset)), "//", "/"); got != tt.want {
			t.Errorf("definition of %s: %s, want %s", tt.needle, got, tt.want)
		}
	}

	for declarations, want := range map[bool]int{true: 6, false: 3} {
		var refs []testLocation
		request(t, h, "textDocument/references", uri(editor), posOf(t, voltEditor, "post-saved", 1), map[string]interface{}{"context": map[string]interface{}{"includeDeclaration": declarations}}, &refs)
		if len(refs) != want {
			t.Errorf("references, declarations %v: %s", declarations, places(refs))
		}
	}
	if v := livewireHover(t, h, uri(editor), voltEditor, "post-saved", 1); !strings.Contains(v, "Listing::refresh()") || !strings.Contains(v, "page.blade.php") {
		t.Errorf("hover: %q", v)
	}
	if got := labels(livewireCompletion(t, h, uri(editor), voltEditor, "post-saved');", 2)); got["post-gone"] == "" || got["post-saved"] == "" {
		t.Errorf("event names in PHP: %v", got)
	}
	if got := labels(livewireCompletion(t, h, uri(page), voltPage, "post-saved')\"", 2)); got["post-gone"] == "" {
		t.Errorf("event names in a view: %v", got)
	}
	if got := labels(livewireCompletion(t, h, uri(page), voltPage, "post-gone')", 2)); got["post-saved"] == "" {
		t.Errorf("event names in a Volt closure: %v", got)
	}

	for needle, want := range map[string]string{"latest->": "Post", "shown->": "Post", "add(2)": "int $by"} {
		if v := livewireHover(t, h, uri(page), voltPage, needle, 1); !strings.Contains(v, want) {
			t.Errorf("hover on %s: %q", needle, v)
		}
	}
	if v := livewireHover(t, h, uri(photo), photoText, "$photo->", 2); !strings.Contains(v, "TemporaryUploadedFile") {
		t.Errorf("an upload: %q", v)
	}
	if v := livewireHover(t, h, uri(photo), photoText, "temporaryUrl", 2); !strings.Contains(v, "string") {
		t.Errorf("its preview: %q", v)
	}

	// Volt's functions declare no member a rename could rewrite.
	for _, needle := range []string{"count +=", "add(1)", "latest->"} {
		var prepared map[string]interface{}
		request(t, h, "textDocument/prepareRename", uri(page), posOf(t, voltPage, needle, 1), nil, &prepared)
		var edit struct{ Changes map[string][]interface{} }
		request(t, h, "textDocument/rename", uri(page), posOf(t, voltPage, needle, 1), map[string]interface{}{"newName": "other"}, &edit)
		if prepared != nil || len(edit.Changes) != 0 {
			t.Errorf("rename of %s: %v, %+v", needle, prepared, edit)
		}
	}
	if got := labels(livewireCompletion(t, h, uri(photo), photoText, "post-gone", 2)); got["post-saved"] == "" {
		t.Errorf("event names in a single-file component's class: %v", got)
	}

	// An edit is followed.
	edited := strings.Replace(voltListing, "post-saved", "post-moved", 1)
	h.notify("textDocument/didOpen", map[string]interface{}{"textDocument": map[string]interface{}{"uri": uri(listing), "languageId": "php", "version": 1, "text": edited}})
	if got := places(livewireDefinition(t, h, uri(editor), voltEditor, "post-saved')->to", 2)); got != "" {
		t.Errorf("after the listener moved: %s", got)
	}
}
