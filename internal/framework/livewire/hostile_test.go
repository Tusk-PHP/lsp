//go:build unix

package livewire

import (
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
// more CPU time than for a small one as many times over. Linear work takes
// as much either way, on a slow machine too; quadratic work takes eight
// times as much at once. CPU time leaves out waiting for a busy machine. The
// least of each counts, and a costly answer is asked for again, for long
// enough that a slow core or a collection doesn't last through it.
func growsWithLength(t *testing.T, name string, work func(n int) func()) {
	t.Helper()
	const size, times, limit, attempts = 1000, 8, 3, 20
	small, large := work(size), work(size*times)
	least := func(d time.Duration, run func()) time.Duration {
		before := cpuTime(t)
		run()
		return min(d, cpuTime(t)-before)
	}
	apart, whole := time.Hour, time.Hour
	for start, n := time.Now(), 0; n < attempts || time.Since(start) < time.Second; n++ {
		apart = least(apart, func() {
			for range times {
				small()
			}
		})
		whole = least(whole, large)
		if whole <= limit*apart {
			return
		}
	}
	t.Fatalf("%s: %v for one view, %v for %d of an eighth of its length", name, whole, apart, times)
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
