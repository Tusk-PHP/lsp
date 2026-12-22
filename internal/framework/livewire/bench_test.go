package livewire

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/framework/laravel/blade"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// largeView is about 1,000 elements of a view as Alpine-heavy apps write it.
func largeView(tail string) string {
	return strings.Repeat(`    <div class="flex items-center gap-2" x-data="{ open: false, toggle() { this.open = !this.open } }" wire:key="row-{{ $row->id }}">
        @if ($row->visible)
            <button type="button" wire:click="save({{ $row->id }}, 'name')" @click="$wire.set('count', 1)">{{ __('Save') }}</button>
        @endif
        <input type="text" wire:model.live="filters.status" class="input">
        <x-icon name="check" />
    </div>
`, 200) + tail
}

func BenchmarkCompletionInALargeView(b *testing.B) {
	v := testViews(b, counterClass)
	src, pos := cursor(b, largeView(`<button wire:click="sa‸">`))
	b.ReportAllocs()
	b.SetBytes(int64(len(src)))
	for b.Loop() {
		if _, ok := v.CompletionsAt(viewURI, src, pos); !ok {
			b.Fatal("no answer")
		}
	}
}

func BenchmarkDiagnoseALargeView(b *testing.B) {
	v := testViews(b, counterClass)
	src := largeView("")
	b.ReportAllocs()
	b.SetBytes(int64(len(src)))
	for b.Loop() {
		if got := v.Diagnose(viewURI, src); len(got) != 0 {
			b.Fatalf("%+v", got[0])
		}
	}
}

// manyComponents adds as many components as a large app has.
func manyComponents(b *testing.B) *Views {
	b.Helper()
	_, v := app(b)
	for i := range 1000 {
		v.Index.IndexFile(fmt.Sprintf("file:///app/app/Livewire/Admin/Panel%d.php", i),
			fmt.Sprintf("<?php\nnamespace App\\Livewire\\Admin;\nclass Panel%d extends \\Livewire\\Component { public int $id = 0; }\n", i))
	}
	return v
}

func BenchmarkCompletionOfAComponentName(b *testing.B) {
	v := manyComponents(b)
	src, pos := cursor(b, `<livewire:‸`)
	b.ReportAllocs()
	for b.Loop() {
		if found, ok := v.CompletionsAt(viewURI, src, pos); !ok || len(found.Items) < 1000 {
			b.Fatal("no answer")
		}
	}
}

func BenchmarkComponentTarget(b *testing.B) {
	v := manyComponents(b)
	src := strings.Repeat("<p>text</p>\n", 1000) + `<livewire:admin.panel500 />`
	pos := textpos.Position{Line: 1000, Character: 20}
	b.ReportAllocs()
	for b.Loop() {
		if _, ok := v.TargetAt(viewURI, src, pos); !ok {
			b.Fatal("no answer")
		}
	}
}

func BenchmarkDiagnoseAViewOfComponents(b *testing.B) {
	v := manyComponents(b)
	src := strings.Repeat("<livewire:admin.panel500 :id=\"1\" /> <livewire:nope />\n", 200)
	b.ReportAllocs()
	for b.Loop() {
		if got := v.Diagnose(viewURI, src); len(got) != 200 {
			b.Fatalf("%d findings", len(got))
		}
	}
}

func BenchmarkReadEvents(b *testing.B) {
	view := largeView("")
	for name, tt := range map[string]struct{ uri, src string }{
		"class":              {counterURI, strings.Replace(counterClass, "public function clear() {}", "public function clear() { $this->dispatch('cleared'); }", 1)},
		"class of no events": {counterURI, counterClass},
		"large view":         {viewURI, view},
	} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(tt.src)))
			for b.Loop() {
				readEvents(tt.uri, tt.src)
			}
		})
	}
}

// manyEvents are the components and views of an app with n events, each
// dispatched and listened for.
func manyEvents(b *testing.B, n int) *Views {
	v, _ := eventViews(b)
	for i := range n {
		id := strconv.Itoa(i)
		uri, src := "file:///app/app/Livewire/C"+id+".php", "<?php\nnamespace App\\Livewire;\nuse Livewire\\Attributes\\On;\nclass C"+id+" extends \\Livewire\\Component {\n#[On('event-"+id+"')] function f() { $this->dispatch('event-"+id+"'); }\n}\n"
		v.Index.IndexFile(uri, src)
		v.Events.IndexFile(uri, src)
	}
	return v
}

func BenchmarkEventTarget(b *testing.B) {
	v := manyEvents(b, 1000)
	src := largeView("") + `<a @click="$dispatch('saved')">`
	line, col := blade.NewLines(src).Position(strings.LastIndex(src, "saved"))
	b.ReportAllocs()
	for b.Loop() {
		if _, ok := v.EventAt(viewURI, src, textpos.Position{Line: line, Character: col}); !ok {
			b.Fatal("no event")
		}
	}
}

func BenchmarkEventItems(b *testing.B) {
	v := manyEvents(b, 1000)
	b.ReportAllocs()
	for b.Loop() {
		v.EventItems()
	}
}
