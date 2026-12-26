package resolve

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/token"
)

// A `@var Type $name` on a foreach types the variable the loop writes, over
// what is iterated, and only in that loop. What an iterator without type
// arguments gives is its template's bound or mixed, never the template's name.
func TestForeachVariableTypes(t *testing.T) {
	src := `<?php
class Item {}
class Special extends Item {}
class Bag implements \IteratorAggregate { public function getIterator(): \Traversable { return new \ArrayIterator([]); } }
class Old implements \IteratorAggregate { /** @return \ArrayIterator */ public function getIterator() {} }
/** @template T of Item
 * @implements \IteratorAggregate<int, T> */
class Typed implements \IteratorAggregate { public function getIterator(): \Iterator {} }
/** @param Item[] $items */
function run(Bag $bag, Old $old, Typed $typed, array $items) {
    foreach ($bag as $a) { $a; }
    foreach ($old as $b) { $b; }
    foreach ($typed as $c) { $c; }
    /** @var $d Special */
    foreach ($bag as $d) { $d; }
    /** @var Special $e */
    foreach ($items as $e) { $e; }
    foreach ($items as $e) { $e . 'next'; }
    /** @var string $k
     * @var Special $g */
    foreach ($items as $k => $g) { $k . 'key'; $g; }
    /** @var Special $h */
    $other = 1;
    foreach ($items as $h) { $h; }
    /** @var Special */
    foreach ($items as $i) { $i; }
    if ($items) {
        /** @var Special $j */
        foreach ($items as $j) { $j; }
    }
    ?>
    <ul>
    <?php /** @var $m Special */ ?>
    <?php foreach ($old as $m): ?>
        <li><?= $m; ?></li>
    <?php endforeach; ?>
    <?php /** @var $n Special */ ?>
    </ul>
    <?php foreach ($items as $n): ?>
        <li><?= $n; ?></li>
    <?php endforeach;
}
`
	idx := symbols.NewIndex()
	idx.RegisterBuiltins()
	idx.IndexFile("file:///a.php", src)
	file := parser.ParseFile(src, token.Latest)
	r := NewEngine(idx).Resolver()
	for _, c := range []struct{ marker, want string }{
		{"$a;", "mixed"},
		{"$b;", "mixed"},
		{"$c;", "Item"},
		{"$d;", "Special"},
		{"$e;", "Special"},
		{"$e . 'next'", "Item"},
		{"$k . 'key'", "string"},
		{"$g;", "Special"},
		{"$h;", "Item"},
		{"$i;", "Item"},
		{"$j;", "Special"},
		{"$m;", "Special"},
		{"$n;", "Item"},
	} {
		i := strings.Index(src, c.marker)
		pos := textpos.Position{Line: strings.Count(src[:i], "\n"), Character: i - strings.LastIndex(src[:i], "\n") - 1}
		if got := r.ResolveVariableTypeTyped(c.marker[:2], r.Lines(src), pos, file).FullString(); got != c.want {
			t.Errorf("%s is %q, want %q", c.marker, got, c.want)
		}
	}
}

// A template bounded by what its own class gives, or by another that is
// bounded by it, has no end to follow.
func TestIterableTemplatesBoundedByThemselves(t *testing.T) {
	src := `<?php
/** @template T of value-of<Loop>
 * @implements \IteratorAggregate<int, T> */
class Loop implements \IteratorAggregate {}
class Child extends Loop {}
/** @template T of value-of<Pong>
 * @implements \IteratorAggregate<int, T> */
class Ping implements \IteratorAggregate {}
/** @template T of key-of<Ping>
 * @implements \IteratorAggregate<T, int> */
class Pong implements \IteratorAggregate {}
/** @template T = value-of<Byname>
 * @implements \IteratorAggregate<int, T> */
class Byname implements \IteratorAggregate {}
/** @template T of value-of<Kid>
 * @implements \IteratorAggregate<int, T> */
class Bounded implements \IteratorAggregate {}
class Kid extends Bounded {}
/** @template T = value-of<Heir>
 * @implements \IteratorAggregate<int, T> */
class Defaulted implements \IteratorAggregate {}
class Heir extends Defaulted {}
function run(Loop $loop, Child $child, Ping $ping, Pong $pong, Byname $byname, Bounded $bounded, Kid $kid, Defaulted $defaulted, Heir $heir) {
    foreach ($loop as $a) { $a; }
    foreach ($child as $b) { $b; }
    foreach ($ping as $c) { $c; }
    foreach ($pong as $d) { $d; }
    foreach ($byname as $e) { $e; }
    foreach ($bounded as $f) { $f; }
    foreach ($kid as $g) { $g; }
    foreach ($defaulted as $h) { $h; }
    foreach ($heir as $i) { $i; }
}
`
	idx := symbols.NewIndex()
	idx.RegisterBuiltins()
	idx.IndexFile("file:///a.php", src)
	file := parser.ParseFile(src, token.Latest)
	r := NewEngine(idx).Resolver()
	for _, marker := range []string{"$a;", "$b;", "$c;", "$d;", "$e;", "$f;", "$g;", "$h;", "$i;"} {
		i := strings.Index(src, marker)
		pos := textpos.Position{Line: strings.Count(src[:i], "\n"), Character: i - strings.LastIndex(src[:i], "\n") - 1}
		if got := r.ResolveVariableTypeTyped(marker[:2], r.Lines(src), pos, file).FullString(); strings.Contains(got, "T") {
			t.Errorf("%s is %q, a template's name", marker, got)
		}
	}
}
