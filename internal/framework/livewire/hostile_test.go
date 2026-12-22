//go:build unix

package livewire

import (
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// Nothing in a view may cost more than its length does: one eight times
// longer takes about eight times as long to answer, not sixty-four.
func TestHostileViews(t *testing.T) {
	collectRarely(t)
	_, v := app(t)
	for name, view := range map[string]func(n int) string{
		"nested brackets": func(n int) string { return `<a wire:click="` + strings.Repeat("save(", n) + `">` },
		"nested arrays": func(n int) string {
			return `<a wire:click="save(` + strings.Repeat("[", n) + strings.Repeat("]", n) + `)">`
		},
		"a long path":       func(n int) string { return `<input wire:model="form` + strings.Repeat(".title", n) + `">` },
		"many calls":        func(n int) string { return `<a wire:click="` + strings.Repeat("clear(), ", n) + `clear">` },
		"slashes":           func(n int) string { return `<a wire:click="` + strings.Repeat("= / ", n) + `">` },
		"strings":           func(n int) string { return `<a wire:click="` + strings.Repeat("'", n) + `">` },
		"escapes":           func(n int) string { return `<a wire:click="'` + strings.Repeat(`\\`, n) + `">` },
		"open templates":    func(n int) string { return `<a wire:click="` + strings.Repeat("`${", n) + `">` },
		"many echoes":       func(n int) string { return `<a wire:click="` + strings.Repeat("{{ $a }}, ", n) + `">` },
		"many attributes":   func(n int) string { return `<a ` + strings.Repeat(`wire:click="clear({{ $a }})" `, n) + `>` },
		"many tags":         func(n int) string { return strings.Repeat(`<a wire:click="clear">`, n) },
		"tags never closed": func(n int) string { return strings.Repeat(`<a wire:click=" `, n) },
		"scopes":            func(n int) string { return strings.Repeat(`<a x-data="{ a: { b: {} } }" wire:click="clear">`, n) },
		"comments":          func(n int) string { return `<a wire:click="` + strings.Repeat("/* ", n) + `">` },
		"scripts":           func(n int) string { return `<a wire:click="clear">` + strings.Repeat("<script></", n) },
		"many components":   func(n int) string { return strings.Repeat(`<livewire:nope />`, n) },
		"a long name":       func(n int) string { return `<livewire:` + strings.Repeat("a.", n) + ` >` },
		"components of any name": func(n int) string {
			var b strings.Builder
			for i := range n {
				b.WriteString("<livewire:gone-" + strconv.Itoa(i) + " />")
			}
			return b.String()
		},
		"a child's attributes":  func(n int) string { return `<livewire:menu ` + strings.Repeat(`:size="1" `, n) + ` >` },
		"children never closed": func(n int) string { return strings.Repeat(`<livewire:menu `, n) + " >" },
		"open components": func(n int) string {
			return strings.Repeat(`<x-a wire:click="nope">`, n) + strings.Repeat("</x-b>", n) + strings.Repeat("</x-a>", n)
		},
	} {
		for question, ask := range map[string]func(src string, end textpos.Position){
			"diagnostics":    func(src string, _ textpos.Position) { v.Diagnose(viewURI, src) },
			"completion":     func(src string, end textpos.Position) { v.CompletionsAt(viewURI, src, end) },
			"target":         func(src string, end textpos.Position) { v.TargetAt(viewURI, src, end) },
			"signature help": func(src string, end textpos.Position) { v.CallAt(viewURI, src, end) },
		} {
			growsWithLength(t, name+", "+question, func(n int) func() {
				src := view(n)
				return func() { ask(src, textpos.Position{Character: len(src) - 2}) }
			})
		}
	}
	// Without blade.Parse, which reads each echo to the end of the view.
	growsWithLength(t, "open echoes", func(n int) func() {
		src := `<a wire:click="` + strings.Repeat("{{ ", n) + `">`
		return func() {
			attributes(src, nil, len(src), func(a attribute) bool {
				readExpression(src, a.value, nil, actionLanguage)
				readExpression(src, a.value, nil, pathLanguage)
				return true
			})
		}
	})
}

// growsWithLength fails when what work returns for one large size takes much
// more CPU time than for as much input in small pieces. Linear work takes as
// much either way, on a slow machine too; quadratic work takes eight times as
// much at once. Only a sample of the small pieces is run, and scaled up. CPU
// time leaves out waiting for a busy machine. The least of each counts, and a
// costly answer is asked for again, for long enough that a slow core or a
// collection doesn't last through it. An answer too quick to measure passes:
// going over the large input once for each of its bytes takes longer.
func growsWithLength(t *testing.T, name string, work func(n int) func()) {
	t.Helper()
	const size, times, sample, limit, attempts = 1000, 8, 2, 3, 20
	const tooQuick = 100 * time.Microsecond
	small, large := work(size), work(size*times)
	least := func(d time.Duration, run func()) time.Duration {
		before := cpuTime(t)
		run()
		return min(d, cpuTime(t)-before)
	}
	apart, whole := time.Hour, time.Hour
	for start, n := time.Now(), 0; n < attempts || time.Since(start) < time.Second; n++ {
		apart = least(apart, func() {
			for range sample {
				small()
			}
		})
		whole = least(whole, large)
		if whole < tooQuick || whole <= limit*apart*times/sample {
			return
		}
	}
	t.Fatalf("%s: %v for one view, %v for %d of an eighth of its length", name, whole, apart*times/sample, times)
}

// collectRarely has garbage collected only once there is a lot of it. Each
// collection reads the whole stack, which deeply nested input makes long, and
// shrinks it for the next answer to grow again: that would count as work that
// grows faster than the length, though none of it is the code's.
func collectRarely(t *testing.T) {
	percent, limit := debug.SetGCPercent(-1), debug.SetMemoryLimit(256<<20)
	t.Cleanup(func() {
		debug.SetGCPercent(percent)
		debug.SetMemoryLimit(limit)
	})
}

// cpuTime is how long this process has run on any core.
func cpuTime(t *testing.T) time.Duration {
	t.Helper()
	var used syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &used); err != nil {
		t.Fatal(err)
	}
	return time.Duration(used.Utime.Nano() + used.Stime.Nano())
}

// Nor may reading the events, the class and the data of a file.
func TestHostileFiles(t *testing.T) {
	collectRarely(t)
	const imports = "<?php\nuse function Livewire\\Volt\\{state, on, with, computed};\nuse Livewire\\Attributes\\On;\n"
	for name, file := range map[string]func(n int) string{
		"dispatches":        func(n int) string { return "<?php\n" + strings.Repeat("$this->dispatch('a');", n) },
		"one after another": func(n int) string { return "<?php\n$this" + strings.Repeat("->dispatch('a')->to('b')", n) + ";" },
		"nested classes": func(n int) string {
			return "<?php\n" + strings.Repeat("new class { function f() { $this->dispatch('a'); ", n)
		},
		"classes": func(n int) string {
			return "<?php\n" + strings.Repeat("new class { #[On('a')] function with() { return ['a' => 1]; } };\n", n)
		},
		"imports": func(n int) string {
			var b strings.Builder
			b.WriteString(imports)
			for i := range n {
				b.WriteString("use function A\\f" + strconv.Itoa(i) + "; use A\\C" + strconv.Itoa(i) + "; #[C] class D {}\n")
			}
			return b.String()
		},
		"states":       func(n int) string { return imports + strings.Repeat("state('a', 1)->locked();", n) },
		"options":      func(n int) string { return imports + "state('a')" + strings.Repeat("->locked()", n) + ";" },
		"properties":   func(n int) string { return imports + "state([" + strings.Repeat("'a' => 1, ", n) + "]);" },
		"variables":    func(n int) string { return imports + "state('a');" + strings.Repeat("$a = computed(fn () => 1);", n) },
		"listeners":    func(n int) string { return imports + "on([" + strings.Repeat("'a' => fn () => 1, ", n) + "]);" },
		"data":         func(n int) string { return imports + "with(" + strings.Repeat("fn () => ", n) + "['a' => 1]);" },
		"open strings": func(n int) string { return imports + strings.Repeat("state('", n) },
		"open tags":    func(n int) string { return strings.Repeat("<?php ", n) },
		"file inputs":  func(n int) string { return strings.Repeat(`<input type="file" wire:model="a">`, n) },
		"attributes": func(n int) string {
			return `<input type="file" ` + strings.Repeat(`wire:model="a" @a.b="$dispatch('a')" `, n) + ">"
		},
		"modifiers": func(n int) string { return `<a @a` + strings.Repeat(`.dot.camel`, n) + `="x">` },
		"calls": func(n int) string {
			return `<a @click="` + strings.Repeat(`$dispatchTo('a', 'b'), $wire.on('a', `, n) + `">`
		},
	} {
		for question, ask := range map[string]func(src string){
			"events":        func(src string) { readEvents(viewURI, src) },
			"events of PHP": func(src string) { readEvents(counterURI, src) },
			"Volt":          func(src string) { FunctionalClass(viewURI, src) },
			"data":          func(src string) { WithData(src, "None") },
			"uploads":       func(src string) { Uploads(src) },
		} {
			growsWithLength(t, name+", "+question, func(n int) func() {
				src := file(n)
				return func() { ask(src) }
			})
		}
	}
}
