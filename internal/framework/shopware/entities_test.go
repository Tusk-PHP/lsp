package shopware

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// dalStub is the part of Shopware's DAL entity definitions build on.
const dalStub = `<?php
namespace Shopware\Core\Framework\DataAbstractionLayer;
class Entity {}
class ArrayEntity extends Entity {}
class EntityCollection {}
abstract class EntityDefinition {
    abstract public function getEntityName(): string;
    public function getCollectionClass(): string { return EntityCollection::class; }
    public function getEntityClass(): string { return ArrayEntity::class; }
}
`

const attributeStub = `<?php
namespace Shopware\Core\Framework\DataAbstractionLayer\Attribute;
#[\Attribute(\Attribute::TARGET_CLASS)]
final class Entity { public function __construct(public string $name, public ?string $parent = null, public ?string $since = null, public string $collectionClass = '') {} }
`

func entityIndex(t *testing.T, files map[string]string) *symbols.Index {
	t.Helper()
	idx := symbols.NewIndex()
	idx.IndexFile("file:///vendor/dal.php", dalStub)
	idx.IndexFile("file:///vendor/attribute.php", attributeStub)
	for uri, src := range files {
		idx.IndexFile(uri, src)
	}
	return idx
}

func TestDiscoverEntities(t *testing.T) {
	idx := entityIndex(t, map[string]string{
		// Core's own shape: the name in a constant, classes through imports.
		"file:///vendor/product.php": `<?php
namespace Shopware\Core\Content\Product;
use Shopware\Core\Framework\DataAbstractionLayer\EntityDefinition;
class ProductDefinition extends EntityDefinition {
    final public const ENTITY_NAME = 'product';
    public function getEntityName(): string { return self::ENTITY_NAME; }
    public function getCollectionClass(): string { return ProductCollection::class; }
    public function getEntityClass(): string { return ProductEntity::class; }
}
`,
		// A plugin's definition with a string name and no collection class,
		// and one that inherits what it doesn't say from another.
		"file:///plugin/example.php": `<?php
namespace Swag\Example;
use Shopware\Core\Framework\DataAbstractionLayer\EntityDefinition;
class ExampleDefinition extends EntityDefinition {
    public function getEntityName(): string { return 'swag_example'; }
    public function getEntityClass(): string { return '\Swag\Example\ExampleEntity'; }
}
class ExampleCopyDefinition extends ExampleDefinition {
    public function getEntityName(): string { return ProductRef::NAME; }
}
class ProductRef { public const NAME = 'swag_example_copy'; }
abstract class BaseDefinition extends EntityDefinition {
    public function getEntityName(): string { return 'abstract_one'; }
}
class NamelessDefinition extends EntityDefinition {
    public function getEntityName(): string { return $this->name; }
}
`,
		// Since 6.6.3 an entity class names its entity itself.
		"file:///plugin/attribute.php": `<?php
namespace Swag\Attr;
use Shopware\Core\Framework\DataAbstractionLayer\Attribute\Entity as EntityAttribute;
use Shopware\Core\Framework\DataAbstractionLayer\Entity;
#[EntityAttribute('swag_attr', collectionClass: AttrCollection::class)]
class AttrEntity extends Entity {}
#[EntityAttribute(name: 'swag_plain')]
class PlainEntity extends Entity {}
`,
	})
	entities := DiscoverEntities(idx)
	want := map[string]Entity{
		"product":           {Name: "product", Definition: `Shopware\Core\Content\Product\ProductDefinition`, EntityClass: `Shopware\Core\Content\Product\ProductEntity`, CollectionClass: `Shopware\Core\Content\Product\ProductCollection`},
		"swag_example":      {Name: "swag_example", Definition: `Swag\Example\ExampleDefinition`, EntityClass: `Swag\Example\ExampleEntity`, CollectionClass: EntityCollectionClass},
		"swag_example_copy": {Name: "swag_example_copy", Definition: `Swag\Example\ExampleCopyDefinition`, EntityClass: `Swag\Example\ExampleEntity`, CollectionClass: EntityCollectionClass},
		"swag_attr":         {Name: "swag_attr", Definition: `Swag\Attr\AttrEntity`, EntityClass: `Swag\Attr\AttrEntity`, CollectionClass: `Swag\Attr\AttrCollection`},
		"swag_plain":        {Name: "swag_plain", Definition: `Swag\Attr\PlainEntity`, EntityClass: `Swag\Attr\PlainEntity`, CollectionClass: EntityCollectionClass},
	}
	all := entities.All()
	if len(all) != len(want) {
		t.Errorf("found %d entities, want %d: %+v", len(all), len(want), all)
	}
	for name, w := range want {
		got, ok := entities.Lookup(name)
		if !ok {
			t.Errorf("%s not found", name)
			continue
		}
		if got.Name != w.Name || got.Definition != w.Definition || got.EntityClass != w.EntityClass || got.CollectionClass != w.CollectionClass {
			t.Errorf("%s = %+v, want %+v", name, got, w)
		}
		if got.URI == "" {
			t.Errorf("%s has no location", name)
		}
	}
	if got, _ := entities.Lookup("product"); got.CollectionType() != `Shopware\Core\Content\Product\ProductCollection` {
		t.Errorf("product holds %q", got.CollectionType())
	}
	if got, _ := entities.Lookup("swag_example"); got.CollectionType() != EntityCollectionClass+`<Swag\Example\ExampleEntity>` {
		t.Errorf("swag_example holds %q", got.CollectionType())
	}
}

// An edited definition is read again on its own; a removed one is forgotten.
func TestEntitiesUpdateFile(t *testing.T) {
	const uri = "file:///plugin/example.php"
	idx := entityIndex(t, map[string]string{uri: `<?php
namespace Swag;
class ExampleDefinition extends \Shopware\Core\Framework\DataAbstractionLayer\EntityDefinition {
    public function getEntityName(): string { return 'swag_old'; }
}
`})
	entities := DiscoverEntities(idx)
	if _, ok := entities.Lookup("swag_old"); !ok {
		t.Fatal("swag_old not found")
	}
	idx.IndexFile(uri, `<?php
namespace Swag;
class ExampleDefinition extends \Shopware\Core\Framework\DataAbstractionLayer\EntityDefinition {
    public function getEntityName(): string { return 'swag_new'; }
}
`)
	entities.UpdateFile(idx, uri)
	if _, ok := entities.Lookup("swag_old"); ok {
		t.Error("swag_old kept after the edit")
	}
	if _, ok := entities.Lookup("swag_new"); !ok {
		t.Error("swag_new not found after the edit")
	}
	idx.RemoveFile(uri)
	entities.UpdateFile(idx, uri)
	if got := entities.All(); len(got) != 0 {
		t.Errorf("entities after removing the file: %+v", got)
	}
}

func TestEntityOfRepository(t *testing.T) {
	for id, want := range map[string]string{"product.repository": "product", "swag_example.repository": "swag_example", ".repository": "", "product": ""} {
		got, ok := EntityOfRepository(id)
		if got != want && ok || ok != (want != "") {
			t.Errorf("%q: %q, %v", id, got, ok)
		}
	}
}
