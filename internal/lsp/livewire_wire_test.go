package lsp

import (
	"strings"
	"testing"
)

const livewireWireView = `<div x-data="{ open: false }">
    <button wire:click="increment">é</button> <i>é</i> <button wire:click="add(1, 2)">+</button>
    <input wire:model="count" wire:dirty>
    <a @click="$wire.count = 1; open = true" wire:click="gone">{{ $count }}</a>
</div>
`

// Requests on `wire:` attributes and $wire go to the component, in a class
// component's view and in a single-file component; PHP in the same view is
// answered as before.
func TestLivewireWireAttributes(t *testing.T) {
	t.Parallel()
	const methods = "    public function add(int $by, int $times = 1): void {}\n\n    public function increment"
	component := strings.Replace(livewireCounter, "    public function increment", methods, 1)
	single := strings.Replace(livewireSingleFile, "    public function increment", methods, 1)
	single = single[:strings.Index(single, "<div>")] + livewireWireView
	classView, singleView := "resources/views/livewire/counter.blade.php", "resources/views/components/⚡counter.blade.php"
	h, root := livewireApp(t, map[string]string{
		"config/livewire.php":      livewire4Config,
		"app/Livewire/Counter.php": component,
		classView:                  livewireWireView,
		singleView:                 single,
	}, classView, singleView)
	defer h.close()

	// posOf counts bytes: the two é before add( are a unit shorter each.
	const units = -2
	for rel, want := range map[string]struct{ text, declared string }{
		classView:  {livewireWireView, "app/Livewire/Counter.php"},
		singleView: {single, singleView},
	} {
		uri, text := livewireURI(root, rel), want.text
		if got := labels(livewireCompletion(t, h, uri, text, `"increment"`, 3)); got["increment"] == "" || got["add"] == "" {
			t.Errorf("%s: wire:click completion: %v", rel, got)
		}
		if got := labels(livewireCompletion(t, h, uri, text, `$wire.count`, len("$wire."))); !strings.HasSuffix(got["count"], ": int") || got["add"] == "" {
			t.Errorf("%s: $wire completion: %v", rel, got)
		}
		if got := labels(livewireCompletion(t, h, uri, text, `wire:dirty`, len("wire:"))); len(got) == 0 {
			t.Errorf("%s: attribute names", rel)
		}
		if v := livewireHover(t, h, uri, text, `add(1`, units); !strings.Contains(v, "int $by") {
			t.Errorf("%s: hover on an action: %q", rel, v)
		}
		if v := livewireHover(t, h, uri, text, `wire:dirty`, 6); !strings.Contains(v, "changes the server doesn't") {
			t.Errorf("%s: hover on an attribute: %q", rel, v)
		}
		for _, method := range []string{"textDocument/definition", "textDocument/declaration"} {
			var locs []testLocation
			request(t, h, method, uri, posOf(t, text, `add(1`, units), nil, &locs)
			if len(locs) != 1 || locs[0].URI != livewireURI(root, want.declared) {
				t.Errorf("%s: %s: %+v", rel, method, locs)
			}
		}
		var help struct {
			ActiveParameter int
			Signatures      []struct{ Label string }
		}
		request(t, h, "textDocument/signatureHelp", uri, posOf(t, text, `add(1, 2`, len("add(1, ")+units), nil, &help)
		if len(help.Signatures) != 1 || help.ActiveParameter != 1 || !strings.HasPrefix(help.Signatures[0].Label, "add(") {
			t.Errorf("%s: signature help: %+v", rel, help)
		}
		if v := livewireHover(t, h, uri, text, "$count }}", 2); !strings.Contains(v, "int") {
			t.Errorf("%s: PHP hover: %q", rel, v)
		}
	}
}
