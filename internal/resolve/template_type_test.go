package resolve

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/token"
)

// Shopware's DAL, as 6.7 declares it: a search result passes its
// collection's element up through template-type<>, and a collection written
// without arguments passes its template's default.
const templateTypeFixture = `<?php
namespace Lib;

/**
 * @template TElement
 * @template TKey of array-key = array-key
 * @implements \IteratorAggregate<TKey, TElement>
 */
abstract class Collection implements \IteratorAggregate {
    /** @return TElement|null */
    public function first() {}
    public function getIterator(): \Traversable {}
}

class Entity {}
class ProductEntity extends Entity {}

/**
 * @template TElement of Entity
 * @extends Collection<TElement, string>
 */
class EntityCollection extends Collection {}

/**
 * @template TElement of ProductEntity = ProductEntity
 * @extends EntityCollection<TElement>
 */
class ProductCollection extends EntityCollection {}

/**
 * @template TEntityCollection of EntityCollection
 * @phpstan-type TElement template-type<TEntityCollection, EntityCollection, 'TElement'>
 * @extends EntityCollection<TElement>
 */
class SearchResult extends EntityCollection {
    /** @return TEntityCollection */
    public function getEntities(): EntityCollection {}
    public function first() { return parent::first(); }
}
`

func TestTemplateTypeAndTemplateDefaults(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///lib.php", templateTypeFixture)
	e := NewEngine(idx)
	tests := []struct{ param, code, want string }{
		{`ProductCollection`, `$x = $p->first();`, `?Lib\ProductEntity`},
		{`ProductCollection`, `foreach ($p as $x) {}`, `Lib\ProductEntity`},
		{`SearchResult<ProductCollection>`, `$x = $p->first();`, `?Lib\ProductEntity`},
		{`SearchResult<ProductCollection>`, `foreach ($p as $x) {}`, `Lib\ProductEntity`},
		{`SearchResult<ProductCollection>`, `$x = $p->getEntities()->first();`, `?Lib\ProductEntity`},
		{`SearchResult<EntityCollection<ProductEntity>>`, `$x = $p->first();`, `?Lib\ProductEntity`},
		// Nothing says which collection: the template's bound.
		{`SearchResult`, `$x = $p->first();`, `?Lib\Entity`},
		// A template without a default stays unbound, as before.
		{`EntityCollection`, `$x = $p->first();`, `?Lib\Entity`},
	}
	for _, tt := range tests {
		src := "<?php\nnamespace Lib;\n/** @param " + tt.param + " $p */\nfunction f($p) {\n" + tt.code + "\n$x;\n}\n"
		got := e.Resolver().ResolveVariableTypeTyped("$x", SplitLines(src), textpos.Position{Line: 5, Character: 1}, parser.ParseFile(src, token.Latest)).FullString()
		if got != tt.want {
			t.Errorf("%s: %s gives %q, want %q", tt.param, tt.code, got, tt.want)
		}
	}
}

// A template-type<> that points back at the class declaring it, directly
// or through another, ends at the template's bound instead of recursing.
func TestTemplateTypeCycleEnds(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///cycle.php", `<?php
namespace Cyc;

class Item {}

/**
 * @template TItem of Item
 */
class Base {
    /** @return TItem */
    public function item() {}
}

/**
 * @phpstan-type TSelf template-type<Loop, Base, 'TItem'>
 * @extends Base<TSelf>
 */
class Loop extends Base {}

/**
 * @phpstan-type TOther template-type<Pong, Base, 'TItem'>
 * @extends Base<TOther>
 */
class Ping extends Base {}

/**
 * @phpstan-type TOther template-type<Ping, Base, 'TItem'>
 * @extends Base<TOther>
 */
class Pong extends Base {}
`)
	e := NewEngine(idx)
	for _, class := range []string{"Loop", "Ping", "Pong"} {
		src := "<?php\nnamespace Cyc;\nfunction f(" + class + " $p) {\n$x = $p->item();\n$x;\n}\n"
		got := e.Resolver().ResolveVariableTypeTyped("$x", SplitLines(src), textpos.Position{Line: 4, Character: 1}, parser.ParseFile(src, token.Latest)).FullString()
		if got != `Cyc\Item` {
			t.Errorf("%s: $x = %q, want the bound Cyc\\Item", class, got)
		}
	}
}

// What template-type<> gives when it can't be worked out.
func TestTemplateTypeEdges(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///lib.php", templateTypeFixture+`
/** @template TValue */
class Box {
    /** @return TValue */
    public function get() {}
}
/** @extends Box<int> */
class IntBox extends Box {}

/**
 * @template TCollection
 * @phpstan-type TOne template-type<TCollection>
 * @phpstan-type TBare template-type<TCollection, EntityCollection, TElement>
 * @phpstan-type TMissing template-type<TCollection, EntityCollection, 'TNope'>
 * @phpstan-type TUnbound template-type<TCollection, Box, 'TValue'>
 */
class Edges {
    /** @return TOne */
    public function one() {}
    /** @return TBare */
    public function bare() {}
    /** @return TMissing */
    public function missing() {}
    /** @return TUnbound */
    public function unbound() {}
}
`)
	e := NewEngine(idx)
	tests := []struct{ param, call, want string }{
		{`Edges<IntBox>`, `unbound`, `int`},
		// Nothing to work it out from: the operator as written. PHPStan
		// takes the template's name quoted only, and TValue has no bound.
		{`Edges<ProductCollection>`, `bare`, `template-type<Lib\ProductCollection, Lib\EntityCollection, Lib\TElement>`},
		{`Edges<ProductCollection>`, `missing`, `template-type<Lib\ProductCollection, Lib\EntityCollection, 'TNope'>`},
		{`Edges`, `unbound`, `template-type<mixed, Lib\Box, 'TValue'>`},
	}
	for _, tt := range tests {
		src := "<?php\nnamespace Lib;\n/** @param " + tt.param + " $p */\nfunction f($p) {\n$x = $p->" + tt.call + "();\n$x;\n}\n"
		got := e.Resolver().ResolveVariableTypeTyped("$x", SplitLines(src), textpos.Position{Line: 5, Character: 1}, parser.ParseFile(src, token.Latest)).FullString()
		if got != tt.want {
			t.Errorf("%s->%s(): %q, want %q", tt.param, tt.call, got, tt.want)
		}
	}
	// One argument is not template-type<> as PHPStan defines it.
	src := "<?php\nnamespace Lib;\n/** @param Edges<ProductCollection> $p */\nfunction f($p) {\n$x = $p->one();\n$x;\n}\n"
	got := e.Resolver().ResolveVariableTypeTyped("$x", SplitLines(src), textpos.Position{Line: 5, Character: 1}, parser.ParseFile(src, token.Latest))
	if strings.Contains(got.FullString(), "Entity") {
		t.Errorf("template-type<> with one argument gave %q", got.FullString())
	}
}
