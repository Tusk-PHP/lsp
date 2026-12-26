package resolve

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/token"
)

// A callback is typed by the other arguments of its call, whichever side of it
// they are on, as array_map() takes the callback before the array.
func TestACallbackIsTypedByTheArgumentsAfterIt(t *testing.T) {
	src := `<?php
class Room { public function code(): string { return ''; } }

/**
 * @param Room[] $rooms
 * @param array<string, Room> $named
 */
function codes(array $rooms, array $named, array $raw) {
    $typed = array_map(fn (Room $room): string => $room->code(), $rooms);
    $inferred = array_map(fn ($a) => $a->code(), $rooms);
    $keyed = array_map(function ($b) { return $b; }, $named);
    $byName = array_map(array: $named, callback: fn ($c) => $c);
    $unknown = array_map(fn ($d) => $d, $raw);
    $declared = array_map(fn ($d): int => 1, $raw);
    $callable = array_map(strtoupper(...), $raw);
    $zipped = array_map(null, $rooms, $raw);
    $two = array_map(fn ($e, int $n): int => $n, $rooms, [1, 2]);
    $nested = array_map(fn ($f) => array_map(fn ($g) => $g, [$f]), $rooms);
    foreach ($typed as $code) { echo $code; }
    $both = both(fn ($h) => $h, fn ($i) => $i, $rooms);
    return $rooms;
}

/**
 * @template T
 * @template U
 * @param callable(T): U $first
 * @param callable(T): T $second
 * @param T[] $items
 * @return U
 */
function both(callable $first, callable $second, array $items) {}
`
	idx := symbols.NewIndex()
	idx.RegisterBuiltins()
	idx.IndexFile("file:///a.php", src)
	file := parser.ParseFile(src, token.Latest)
	r := NewEngine(idx).Resolver()
	at := func(marker string) textpos.Position {
		i := strings.LastIndex(src, marker)
		if i < 0 {
			t.Fatalf("no %q", marker)
		}
		return textpos.Position{Line: strings.Count(src[:i], "\n"), Character: i - strings.LastIndex(src[:i], "\n") - 1}
	}
	for _, c := range []struct{ name, marker, want string }{
		{"$typed", "return $rooms", "array<int, string>"},
		{"$inferred", "return $rooms", "array<int, string>"},
		{"$keyed", "return $rooms", "array<string, Room>"},
		{"$byName", "return $rooms", "array<string, Room>"},
		{"$unknown", "return $rooms", "array<array-key, mixed>"},
		{"$declared", "return $rooms", "array<array-key, int>"},
		{"$callable", "return $rooms", "array<array-key, string>"},
		{"$zipped", "return $rooms", "array"},
		{"$two", "return $rooms", "array<int, int>"},
		{"$nested", "return $rooms", "array<int, array<int, Room>>"},
		{"$both", "return $rooms", "Room"},
		{"$code", "$code; }", "string"},
		{"$a", "$a->code()", "Room"},
		{"$b", "$b; }", "Room"},
		{"$c", "$c);", "Room"},
		{"$d", "$d, $raw", "mixed"},
		{"$g", "$g, [", "Room"},
		{"$i", "$i, $rooms", "Room"},
	} {
		if got := r.ResolveVariableTypeTyped(c.name, r.Lines(src), at(c.marker), file).FullString(); got != c.want {
			t.Errorf("%s at %q is %q, want %q", c.name, c.marker, got, c.want)
		}
	}
}
