package livewire

import (
	"strings"
	"testing"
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
