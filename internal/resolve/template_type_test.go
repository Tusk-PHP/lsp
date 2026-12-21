package resolve

import (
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
