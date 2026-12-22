package lsp

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// livewireClassBody is a component whose class uses its own members, with
// more PHP and a use of each in the markup.
const livewireClassBody = `<?php

use App\Models\Post;
use %s;

new class extends Component {
    public Post $post;
    public int $count = 0;
    public int $total = 0;

    public function raise(int $by, string $why = ''): int
    {
        $this->count += $by;
        return $this->count;
    }

    #[\Livewire\Attributes\On('saved')]
    public function twice(): void
    {
        $this->raise(2);
        $this->dispatch('');
        new Invoi;
        /**/ $this->
    }
};
?>

<div>
    <b>é {{ $this->raise(1) }}</b> {{ $this->count }}
    <h1 title="{{ Post::class }}">{{ $post->title }}</h1>
</div>
`

// lineTexts are the ranges found in uri, as `line:text`, in order.
func lineTexts(text string, locs []testLocation, uri string) []string {
	lines := strings.Split(text, "\n")
	var out []string
	for _, l := range locs {
		if l.URI != uri {
			continue
		}
		units := []rune(lines[l.Range.Start.Line])
		out = append(out, fmt.Sprintf("%02d:%s", l.Range.Start.Line+1, string(units[l.Range.Start.Character:l.Range.End.Character])))
	}
	slices.Sort(out)
	return out
}

func TestLivewireClassBodyOfASingleFileComponent(t *testing.T) {
	t.Parallel()
	for name, base := range map[string]string{"livewire 4": `Livewire\Component`, "volt": `Livewire\Volt\Component`} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			view := "resources/views/livewire/counter.blade.php"
			text := fmt.Sprintf(livewireClassBody, base)
			h, root := livewireApp(t, map[string]string{
				"config/livewire.php":                             livewire4Config,
				"app/Models/Invoice.php":                          "<?php\nnamespace App\\Models;\nclass Invoice {}\n",
				"vendor/livewire/livewire/src/Volt/Component.php": "<?php\nnamespace Livewire\\Volt;\nabstract class Component extends \\Livewire\\Component {}\n",
				view: text,
			}, view)
			defer h.close()
			uri := livewireURI(root, view)

			members := labels(livewireCompletion(t, h, uri, text, "/**/ $this->", len("/**/ $this->")))
			for _, want := range []string{"raise", "twice", "count", "post", "skipRender"} {
				if _, ok := members[want]; !ok {
					t.Errorf("$this-> in the class should list %s, got %v", want, members)
				}
			}
			if v := livewireHover(t, h, uri, text, "raise(2)", 2); !strings.Contains(v, "int $by") {
				t.Errorf("hover on a method the class calls: %q", v)
			}
			if v := livewireHover(t, h, uri, text, "count += ", 2); !strings.Contains(v, "int") {
				t.Errorf("hover on a property the class reads: %q", v)
			}
			if got := lineTexts(text, livewireDefinition(t, h, uri, text, "raise(2)", 2), uri); !slices.Equal(got, []string{"11:raise"}) {
				t.Errorf("definition of a method the class calls: %v", got)
			}
			if got := lineTexts(text, livewireDefinition(t, h, uri, text, "count += ", 2), uri); !slices.Equal(got, []string{"08:$count"}) {
				t.Errorf("definition of a property the class reads: %v", got)
			}
			var help struct{ Signatures []struct{ Label string } }
			request(t, h, "textDocument/signatureHelp", uri, posOf(t, text, "raise(2)", len("raise(")), nil, &help)
			if len(help.Signatures) != 1 || !strings.Contains(help.Signatures[0].Label, "raise(int $by") {
				t.Errorf("signature help in the class: %+v", help)
			}

			raise := []string{"11:raise", "20:raise", "29:raise"}
			count := []string{"08:$count", "13:count", "14:count", "29:count"}
			for _, c := range []struct {
				needle string
				want   []string
			}{
				{"raise(int", raise}, {"raise(2)", raise}, {"raise(1)", raise},
				{"$count = 0", count}, {"count += ", count}, {"count }}", count},
				{"Post $post", []string{"03:Post", "07:Post", "30:Post"}},
				{"Post::class", []string{"03:Post", "07:Post", "30:Post"}},
				{"$by, ", []string{"11:$by", "13:$by"}},
			} {
				var locs []testLocation
				request(t, h, "textDocument/references", uri, posOf(t, text, c.needle, 1), map[string]interface{}{"context": map[string]interface{}{"includeDeclaration": true}}, &locs)
				if got := lineTexts(text, locs, uri); !slices.Equal(got, c.want) {
					t.Errorf("references of %q: %v, want %v", c.needle, got, c.want)
				}
				var marks []testLocation
				request(t, h, "textDocument/documentHighlight", uri, posOf(t, text, c.needle, 1), nil, &marks)
				for i := range marks {
					marks[i].URI = uri
				}
				if got := lineTexts(text, marks, uri); !slices.Equal(got, c.want) {
					t.Errorf("highlights of %q: %v, want %v", c.needle, got, c.want)
				}
				var edit struct{ Changes map[string][]testLocation }
				request(t, h, "textDocument/rename", uri, posOf(t, text, c.needle, 1), map[string]interface{}{"newName": "renamed"}, &edit)
				for i := range edit.Changes[uri] {
					edit.Changes[uri][i].URI = uri
				}
				if got := lineTexts(text, edit.Changes[uri], uri); !slices.Equal(got, c.want) {
					t.Errorf("rename of %q edits %v, want %v", c.needle, got, c.want)
				}
			}
			var uses []testLocation
			request(t, h, "textDocument/references", uri, posOf(t, text, "raise(1)", 1), map[string]interface{}{"context": map[string]interface{}{"includeDeclaration": false}}, &uses)
			if got := lineTexts(text, uses, uri); !slices.Equal(got, raise[1:]) {
				t.Errorf("uses of raise() from the markup: %v", got)
			}
			event := labels(livewireCompletion(t, h, uri, text, "dispatch('')", len("dispatch('")))
			if _, ok := event["saved"]; !ok {
				t.Errorf("an event's name in the class: %v", event)
			}
			var items []struct {
				Label               string
				AdditionalTextEdits []struct{ NewText string }
			}
			request(t, h, "textDocument/completion", uri, posOf(t, text, "new Invoi", len("new Invoi")), nil, &items)
			imported := false
			for _, it := range items {
				for _, e := range it.AdditionalTextEdits {
					imported = imported || it.Label == "Invoice" && strings.Contains(e.NewText, `use App\Models\Invoice;`)
				}
			}
			if !imported {
				t.Errorf("a class completed in the class is imported there: %+v", items)
			}
			var prepared struct {
				Range       struct{ Start struct{ Line, Character int } }
				Placeholder string
			}
			request(t, h, "textDocument/prepareRename", uri, posOf(t, text, "raise(2)", 2), nil, &prepared)
			if prepared.Placeholder != "raise" || prepared.Range.Start.Line != 19 {
				t.Errorf("prepareRename in the class: %+v", prepared)
			}
		})
	}
}
