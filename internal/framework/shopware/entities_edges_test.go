package shopware

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// Vendor files are indexed without their text: a definition there is read
// from disk, and one whose file is gone defines nothing.
func TestDiscoverEntitiesInVendorFiles(t *testing.T) {
	const definition = `<?php
namespace Shopware\Core\Content\Product;
class ProductDefinition extends \Shopware\Core\Framework\DataAbstractionLayer\EntityDefinition {
    public function getEntityName(): string { return 'product'; }
}
`
	path := filepath.Join(t.TempDir(), "ProductDefinition.php")
	if err := os.WriteFile(path, []byte(definition), 0o644); err != nil {
		t.Fatal(err)
	}
	idx := entityIndex(t, nil)
	idx.IndexFileWithSource(symbols.PathToURI(path), definition, symbols.SourceVendor)
	product, ok := DiscoverEntities(idx).Lookup("product")
	if !ok || product.RepositoryID() != "product.repository" || product.URI != symbols.PathToURI(path) {
		t.Fatalf("product from a vendor file: %+v, %v", product, ok)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if all := DiscoverEntities(idx).All(); len(all) != 0 {
		t.Errorf("entities from a removed vendor file: %+v", all)
	}
}

// What a definition says in ways this doesn't read defines nothing, or the
// parent's answer, rather than a wrong entity.
func TestEntityDefinitionEdges(t *testing.T) {
	idx := entityIndex(t, map[string]string{"file:///plugin/edges.php": `<?php
namespace Swag\Edges;
use Shopware\Core\Framework\DataAbstractionLayer\EntityDefinition;
use Shopware\Core\Framework\DataAbstractionLayer\Attribute\Entity as EntityAttribute;
use Shopware\Core\Framework\DataAbstractionLayer\Entity;
class Names {
    public const PLAIN = 'swag_from_constant';
    public const ENTITY = 'Swag\Edges\ConstEntity';
    public const COMPUTED = self::PLAIN . '_x';
    public const LOOP = self::LOOP_BACK . 'a', LOOP_BACK = self::LOOP . 'b';
    public const CALLED = PHP_OS . '_x';
}
// The entity class in a constant, and no leading backslash.
class ConstDefinition extends EntityDefinition {
    public function getEntityName(): string { return Names::PLAIN; }
    public function getEntityClass(): string { return Names::ENTITY; }
    public function getCollectionClass(): string { return 'Swag\Edges\ConstCollection'; }
}
// A parent that isn't indexed: not known to be a definition at all.
class OrphanDefinition extends UnknownDefinition {
    public function getEntityName(): string { return 'swag_orphan'; }
}
// A constant put together from others.
class ComputedDefinition extends EntityDefinition {
    public function getEntityName(): string { return Names::COMPUTED; }
}
// Names this reads nothing from.
class LoopDefinition extends EntityDefinition {
    public function getEntityName(): string { return Names::LOOP; }
}
class CalledDefinition extends EntityDefinition {
    public function getEntityName(): string { return Names::CALLED; }
}
class MissingConstantDefinition extends EntityDefinition {
    public function getEntityName(): string { return Names::NOPE; }
}
class ParentNameDefinition extends ConstDefinition {
    public function getEntityName(): string { return parent::ENTITY_NAME; }
    public function getEntityClass(): string { return $this->entityClass::class; }
}
class ClassNameDefinition extends EntityDefinition {
    public function getEntityName(): string { return Names::class; }
}
class NoReturnDefinition extends EntityDefinition {
    public function getEntityName(): string { throw new \LogicException(); }
}
// #[Entity] needs its name; a collection class may be a string.
#[EntityAttribute]
class NamelessEntity extends Entity {}
#[EntityAttribute('swag_string_collection', collectionClass: '\Swag\Edges\StringCollection')]
class StringCollectionEntity extends Entity {}
`})
	entities := DiscoverEntities(idx)
	want := map[string]Entity{
		"swag_from_constant":     {EntityClass: `Swag\Edges\ConstEntity`, CollectionClass: `Swag\Edges\ConstCollection`},
		"swag_from_constant_x":   {EntityClass: ArrayEntityClass, CollectionClass: EntityCollectionClass},
		"swag_string_collection": {EntityClass: `Swag\Edges\StringCollectionEntity`, CollectionClass: `Swag\Edges\StringCollection`},
	}
	all := entities.All()
	if len(all) != len(want) {
		t.Errorf("entities: %+v", all)
	}
	for name, w := range want {
		got, ok := entities.Lookup(name)
		if !ok || got.EntityClass != w.EntityClass || got.CollectionClass != w.CollectionClass {
			t.Errorf("%s = %+v, %v; want %+v", name, got, ok, w)
		}
	}
	// ParentNameDefinition inherits ConstDefinition's name, which is taken.
	if got, _ := entities.Lookup("swag_from_constant"); got.Definition != `Swag\Edges\ConstDefinition` {
		t.Errorf("swag_from_constant is defined by %s", got.Definition)
	}
}

// Scan reads every indexed file, but one updated meanwhile stays current;
// re-reading a file that defines no entity, before or after, changes nothing.
func TestEntitiesScan(t *testing.T) {
	idx := entityIndex(t, map[string]string{
		"file:///plugin/a.php": `<?php
class ADefinition extends \Shopware\Core\Framework\DataAbstractionLayer\EntityDefinition {
    public function getEntityName(): string { return 'swag_a'; }
}
`,
		"file:///plugin/other.php": "<?php\nclass Other {}\n",
	})
	entities := NewEntities()
	entities.UpdateFile(idx, "file:///plugin/other.php")
	if len(entities.All()) != 0 {
		t.Fatalf("entities from a file that defines none: %+v", entities.All())
	}
	entities.Scan(idx)
	if _, ok := entities.Lookup("swag_a"); !ok {
		t.Fatal("swag_a not found after a scan")
	}
	entities.UpdateFile(idx, "file:///plugin/other.php")
	if _, ok := entities.Lookup("swag_a"); !ok || len(entities.All()) != 1 {
		t.Errorf("after re-reading an unrelated file: %+v", entities.All())
	}
	scan := entities.scans.Begin(&entities.mu)
	found := DiscoverEntities(idx)
	idx.IndexFile("file:///plugin/a.php", `<?php
class ADefinition extends \Shopware\Core\Framework\DataAbstractionLayer\EntityDefinition {
    public function getEntityName(): string { return 'swag_renamed'; }
}
`)
	entities.UpdateFile(idx, "file:///plugin/a.php")
	entities.finishScan(scan, found, idx)
	if _, ok := entities.Lookup("swag_renamed"); !ok || len(entities.All()) != 1 {
		t.Errorf("after an edit during a scan: %+v", entities.All())
	}
}
