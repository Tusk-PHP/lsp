//go:build unix

package livewire

import (
	"strings"
	"testing"
)

// Finding a member's uses costs what the view's length does.
func TestHostileViewsForUses(t *testing.T) {
	collectRarely(t)
	for name, view := range map[string]func(n int) string{
		"many actions": func(n int) string { return `<a wire:click="` + strings.Repeat("save(count), ", n) + `save">` },
		"many tags": func(n int) string {
			return strings.Repeat(`<a wire:click="save" wire:model="count">{{ $count }}</a>`, n)
		},
		"many children":         func(n int) string { return strings.Repeat(`<livewire:counter :count="1" />`, n) },
		"a child's attributes":  func(n int) string { return `<livewire:counter ` + strings.Repeat(`:count="1" `, n) + ` >` },
		"children never closed": func(n int) string { return strings.Repeat(`<livewire:counter :count="1" `, n) },
		"templates":             func(n int) string { return "<a @click=\"" + strings.Repeat("`${$wire.count ", n) + `">` },
		"templates closed":      func(n int) string { return "<a @click=\"" + strings.Repeat("`${$wire.count}` ", n) + `">` },
		"braces": func(n int) string {
			return "<a @click=\"`${" + strings.Repeat("{", n) + "count" + strings.Repeat("}", n) + `">`
		},
		"scripts":         func(n int) string { return strings.Repeat("<script>$wire.count</script>", n) },
		"scopes":          func(n int) string { return strings.Repeat(`<a x-data="{ count: 1 }" wire:click="count">`, n) },
		"open components": func(n int) string { return strings.Repeat(`<x-a wire:click="count">`, n) },
		"errors":          func(n int) string { return strings.Repeat("@error('count') {{ $message }} @enderror ", n) },
		"open errors":     func(n int) string { return strings.Repeat("@error('count') {{ $message }} ", n) },
		"variables":       func(n int) string { return strings.Repeat("{{ $count }} ", n) },
		"compacts":        func(n int) string { return "{{ $count }}" + strings.Repeat("{{ compact('count', compact( }}", n) },
		"paths":           func(n int) string { return `<a wire:model="count` + strings.Repeat(".count", n) + `">` },
	} {
		for _, member := range []string{"Counter::$count", "Saves::save"} {
			v := usedBy(t, false, "Counter")
			m := memberOf(t, v, member)
			growsWithLength(t, name+", "+member, func(n int) func() {
				src := view(n)
				return func() { v.Uses(viewURI, src, m) }
			})
		}
	}
	for name, class := range map[string]func(n int) string{
		"rules": func(n int) string { return "protected $rules = [" + strings.Repeat("'count' => '', ", n) + "];" },
		"calls": func(n int) string { return "function x() {" + strings.Repeat("$this->reset('count');", n) + "}" },
		"chains": func(n int) string {
			return "function x() { $this" + strings.Repeat("->a->a->reset('count')", n) + "; }"
		},
		"arrays": func(n int) string {
			return "protected $rules = " + strings.Repeat("['count' => ", n) + "1" + strings.Repeat("]", n) + ";"
		},
	} {
		v := usedBy(t, false, "Counter")
		m := memberOf(t, v, "Counter::$count")
		growsWithLength(t, name, func(n int) func() {
			src := "<?php\nnamespace App\\Livewire;\nclass Counter extends \\Livewire\\Component { " + class(n) + " }"
			return func() { v.PHPUses(src, m) }
		})
	}
}
