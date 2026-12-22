package analyzer

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// References to a component's property among 300 views that all have a word
// like it, 60 of them rendered by the component.
func BenchmarkLivewireMemberReferences(b *testing.B) {
	a, files, read := memberAnalyzer(b)
	view := strings.Repeat("<b wire:click=\"save\" wire:model=\"count\" @click=\"$wire.count\">{{ $count }} {{ $this->count }}</b>\n", 50)
	for i := range 300 {
		uri := fmt.Sprintf("file:///app/resources/views/part%d.blade.php", i)
		files[uri] = view
		a.index.AddTemplateFile(uri)
	}
	views := *a.livewireViews
	counter := []*symbols.Symbol{a.index.Lookup(`App\Livewire\Counter`)}
	views.Renderers = func(uri string) []*symbols.Symbol {
		if strings.HasSuffix(uri, "0.blade.php") || strings.HasSuffix(uri, "5.blade.php") {
			return counter
		}
		return nil
	}
	views.Given = func(uri, _ string) ([]*symbols.Symbol, bool) { return views.Renderers(uri), false }
	a.SetLivewireViews(&views)
	pos := positionOf(b, memberClass, "$count = 0")
	b.ReportAllocs()
	for b.Loop() {
		if locs := a.FindAllReferences(memberClassURI, memberClass, pos, read); len(locs) < 60*200 {
			b.Fatal(len(locs))
		}
	}
}
