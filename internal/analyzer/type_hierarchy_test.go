package analyzer

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
)

func TestTypeHierarchy(t *testing.T) {
	shapes := `<?php
namespace App;
interface Shape {}
/** @deprecated */
abstract class Base implements Shape, \Countable {}
class Square extends Base { public function count(): int { return 0; } }
class Circle extends Base {}
`
	use := `<?php
namespace App;
function f(Base $b) { return $b->count(); }
`
	a, _ := setupRenameAnalyzer(map[string]string{"file:///shapes.php": shapes, "file:///use.php": use})
	at := func(needle string) protocol.Position {
		i := strings.Index(use, needle)
		return protocol.Position{Line: strings.Count(use[:i], "\n"), Character: i - strings.LastIndex(use[:i], "\n") - 1}
	}
	names := func(items []protocol.TypeHierarchyItem) []string {
		var out []string
		for _, item := range items {
			out = append(out, item.Name)
		}
		slices.Sort(out)
		return out
	}

	prepare := func(needle string) []protocol.TypeHierarchyItem {
		items, _ := a.PrepareTypeHierarchy("file:///use.php", use, at(needle), nil)
		return items
	}
	supertypes := func(item protocol.TypeHierarchyItem) []protocol.TypeHierarchyItem {
		items, _ := a.Supertypes(context.Background(), item, nil)
		return items
	}
	subtypes := func(item protocol.TypeHierarchyItem) []protocol.TypeHierarchyItem {
		items, _ := a.Subtypes(context.Background(), item, nil)
		return items
	}

	prepared := prepare("Base")
	if len(prepared) != 1 {
		t.Fatalf("prepare on a class name: got %+v", prepared)
	}
	base := prepared[0]
	if base.Name != "Base" || base.Detail != "App · implements Countable" || base.Kind != protocol.SymbolKindClass || base.URI != "file:///shapes.php" || base.Range.Start.Line != 4 {
		t.Errorf("item: %+v", base)
	}
	if !slices.Equal(base.Tags, []protocol.SymbolTag{protocol.SymbolTagDeprecated}) {
		t.Errorf("a deprecated class is tagged: %v", base.Tags)
	}
	if got := names(supertypes(base)); !slices.Equal(got, []string{"Shape"}) {
		t.Errorf("supertypes: %v (builtin interfaces have no location to open, the detail names them)", got)
	}
	if got := names(subtypes(base)); !slices.Equal(got, []string{"Circle", "Square"}) {
		t.Errorf("subtypes: %v", got)
	}
	if got := subtypes(protocol.TypeHierarchyItem{}); got == nil || len(got) != 0 {
		t.Errorf("an item that names no class has no subtypes: %#v", got)
	}
	if got := prepare("count"); got != nil {
		t.Errorf("a method is not a type: %+v", got)
	}
}

// spelled is what rng covers in src.
func spelled(src string, rng protocol.Range) string {
	offset := func(pos protocol.Position) int {
		i := 0
		for range pos.Line {
			i += strings.IndexByte(src[i:], '\n') + 1
		}
		return i + pos.Character
	}
	return src[offset(rng.Start):offset(rng.End)]
}

func positionIn(src, needle string) protocol.Position {
	i := strings.Index(src, needle)
	return protocol.Position{Line: strings.Count(src[:i], "\n"), Character: i - strings.LastIndex(src[:i], "\n") - 1}
}

func TestTypeHierarchyRanges(t *testing.T) {
	const uri = "file:///shapes.php"
	src := `<?php
namespace App;
interface Shape {}
abstract class Base implements Shape
{
    public function area(): int { return 0; }
}
function make() { return new class extends Base {}; }
`
	a, _ := setupRenameAnalyzer(map[string]string{uri: src})
	open := ""
	read := func(string) string { return open }
	check := func(when, src string, item protocol.TypeHierarchyItem, name, declaration string) {
		t.Helper()
		if got := spelled(src, item.SelectionRange); got != name {
			t.Errorf("%s: selectionRange covers %q, want %q", when, got, name)
		}
		if got := spelled(src, item.Range); got != declaration {
			t.Errorf("%s: range covers %q, want %q", when, got, declaration)
		}
	}
	base := "abstract class Base implements Shape\n{\n    public function area(): int { return 0; }\n}"

	items, sources := a.PrepareTypeHierarchy(uri, src, positionIn(src, "Base implements"), read)
	if len(items) != 1 {
		t.Fatalf("prepare: %+v", items)
	}
	check("prepare", src, items[0], "Base", base)
	if sources[uri] != src {
		t.Errorf("the text the ranges were found in is returned: %q", sources)
	}
	up, _ := a.Supertypes(context.Background(), items[0], read)
	if len(up) != 1 {
		t.Fatalf("supertypes: %+v", up)
	}
	check("supertypes", src, up[0], "Shape", "interface Shape {}")
	down, _ := a.Subtypes(context.Background(), items[0], read)
	if len(down) != 1 {
		t.Fatalf("subtypes: %+v", down)
	}
	check("an anonymous class", src, down[0], "class", "class extends Base {}")

	// The open text is ahead of the index, as it is while a large file is
	// being indexed: the class is found by its name in the open text.
	open = strings.Replace(src, "interface Shape {}", "// new\n// lines\ninterface Shape { const A = 1; }", 1)
	up, sources = a.Supertypes(context.Background(), items[0], read)
	if len(up) != 1 || sources[uri] != open {
		t.Fatalf("supertypes with unsaved edits: %+v in %q", up, sources)
	}
	check("unsaved edits", open, up[0], "Shape", "interface Shape { const A = 1; }")

	// A class the open text no longer has keeps the place the index gives it.
	open = "<?php\n"
	if up, _ = a.Supertypes(context.Background(), items[0], read); len(up) != 1 || up[0].Range != up[0].SelectionRange || up[0].Range.Start.Line != 2 {
		t.Errorf("a class gone from the open text: %+v", up)
	}

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if got, _ := a.Subtypes(cancelled, items[0], read); len(got) != 0 {
		t.Errorf("a cancelled request reads no more files: %+v", got)
	}
}

func TestTypeHierarchyOfAClassDeclaredTwice(t *testing.T) {
	const uri = "file:///twice.php"
	src := `<?php
if (PHP_VERSION_ID < 80000) {
    class Twice { const OLD = 1; }
} else {
    class Twice { const NEW = 1; }
}
`
	a, _ := setupRenameAnalyzer(map[string]string{uri: src})
	items, _ := a.PrepareTypeHierarchy(uri, src, positionIn(src, "Twice"), nil)
	if len(items) != 1 {
		t.Fatalf("prepare: %+v", items)
	}
	if indexed := a.index.Lookup("Twice").Range; items[0].SelectionRange != indexed {
		t.Errorf("the item is the declaration the index resolves the name to: %+v, want %+v", items[0].SelectionRange, indexed)
	}
	if got := spelled(src, items[0].Range); !strings.HasPrefix(got, "class Twice {") {
		t.Errorf("range covers %q", got)
	}
}

func TestTypeHierarchyWithoutData(t *testing.T) {
	const uri = "file:///shapes.php"
	src := `<?php
interface Shape { public function area(): int; }
class Base implements Shape { public function area(): int { return 0; } }
class Square extends Base {}
`
	a, _ := setupRenameAnalyzer(map[string]string{uri: src})
	at := func(uri, needle string) protocol.TypeHierarchyItem {
		pos := positionIn(src, needle)
		return protocol.TypeHierarchyItem{URI: uri, SelectionRange: protocol.Range{Start: pos, End: pos}}
	}
	up, _ := a.Supertypes(context.Background(), at(uri, "Base implements"), nil)
	down, _ := a.Subtypes(context.Background(), at(uri, "Base implements"), nil)
	if len(up) != 1 || up[0].Name != "Shape" || len(down) != 1 || down[0].Name != "Square" {
		t.Errorf("resolved from its place: supertypes %+v, subtypes %+v", up, down)
	}
	for name, item := range map[string]protocol.TypeHierarchyItem{
		"a keyword":    at(uri, "class Base"),
		"a method":     at(uri, "area(): int {"),
		"another file": at("file:///other.php", "Base implements"),
	} {
		if got, _ := a.Supertypes(context.Background(), item, nil); got == nil || len(got) != 0 {
			t.Errorf("%s is no class, got %#v", name, got)
		}
	}
}

func TestTypeHierarchyDetailNamesBuiltinSupertypes(t *testing.T) {
	const uri = "file:///builtins.php"
	src := `<?php
namespace App {
class Failure extends \RuntimeException implements \Countable, \JsonSerializable, Marker {}
interface Marker extends \Traversable {}
class Plain implements Marker, \Missing {}
class Sloppy extends plain {}
}
namespace {
class Listing implements \iteratoraggregate {}
class Bare {}
}
`
	a, _ := setupRenameAnalyzer(map[string]string{uri: src})
	for needle, want := range map[string]string{
		"Failure extends":    `App · extends RuntimeException, implements Countable, JsonSerializable`,
		"Marker extends":     `App · extends Traversable`,
		"Plain implements":   `App`,
		"Listing implements": `implements IteratorAggregate`,
		"Bare":               ``,
	} {
		items, _ := a.PrepareTypeHierarchy(uri, src, positionIn(src, needle), nil)
		if len(items) != 1 || items[0].Detail != want {
			t.Errorf("%s: got %+v, want detail %q", needle, items, want)
		}
	}
	sloppy, _ := a.PrepareTypeHierarchy(uri, src, positionIn(src, "Sloppy"), nil)
	if up, _ := a.Supertypes(context.Background(), sloppy[0], nil); len(up) != 1 || up[0].Name != "Plain" {
		t.Errorf("a parent written in another case: %+v", up)
	}
}

func TestPrepareTypeHierarchyOnClassKeywords(t *testing.T) {
	const uri = "file:///keywords.php"
	src := `<?php
namespace App;
class Base {}
class Child extends Base {
    public function a(): static { return new self(); }
    public function b(): self { return static::make(); }
    public function c() { parent::c(); return new parent(); }
    public function d() {
        return new class extends Child {
            public function e(): self { return parent::d(); }
        };
    }
}
class Failure extends \Exception { public function f() { return parent::getMessage(); } }
function outside(): self {}
`
	a, _ := setupRenameAnalyzer(map[string]string{uri: src})
	for needle, want := range map[string]string{
		"static {":             "Child",
		"self();":              "Child",
		"self { return static": "Child",
		"static::make":         "Child",
		"parent::c":            "Base",
		"parent();":            "Base",
		"self { return parent": "class@anonymous",
		"parent::d":            "Child",
		"parent::getMessage":   "", // Exception has nowhere to open
		"self {}":              "",
	} {
		items, _ := a.PrepareTypeHierarchy(uri, src, positionIn(src, needle), nil)
		got := ""
		if len(items) == 1 {
			got = items[0].Name
		}
		if got != want {
			t.Errorf("on %q: got %q, want %q", needle, got, want)
		}
	}
}
