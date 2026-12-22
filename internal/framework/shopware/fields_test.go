package shopware

import (
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// dalFieldStub is the part of the DAL that entity fields are made of, with
// the constructors Shopware 6.7 gives them.
const dalFieldStub = `<?php
namespace Shopware\Core\Framework\DataAbstractionLayer\Field {
    abstract class Field { public function __construct(protected string $propertyName) {} public function addFlags(...$flags): static { return $this; } }
    abstract class AssociationField extends Field {}
    class StringField extends Field { public function __construct(private string $storageName, string $propertyName, private int $maxLength = 255) { parent::__construct($propertyName); } }
    class EmailField extends StringField {}
    class IdField extends Field { public function __construct(protected string $storageName, string $propertyName) { parent::__construct($propertyName); } }
    class JsonField extends Field { public function __construct(protected string $storageName, string $propertyName, protected array $propertyMapping = []) { parent::__construct($propertyName); } }
    class CustomFields extends JsonField { public function __construct(string $storageName = 'custom_fields', string $propertyName = 'customFields') { parent::__construct($storageName, $propertyName); } }
    class FkField extends Field { public function __construct(protected string $storageName, string $propertyName, protected string $referenceClass) { parent::__construct($propertyName); } }
    class DateTimeField extends Field { public function __construct(private string $storageName, string $propertyName) { parent::__construct($propertyName); } }
    class CreatedAtField extends DateTimeField { public function __construct() { parent::__construct('created_at', 'createdAt'); } }
    class UpdatedAtField extends DateTimeField { public function __construct() { parent::__construct('updated_at', 'updatedAt'); } }
    class VersionField extends FkField { public function __construct() { parent::__construct('version_id', 'versionId', 'x'); } }
    class ReferenceVersionField extends FkField {
        public function __construct(string $definition, ?string $storageName = null) {
            $propertyName = lcfirst($definition);
            parent::__construct($storageName, $propertyName, 'x');
        }
    }
    class TranslatedField extends Field { public function __construct(string $propertyName, private bool $useForSorting = false) { parent::__construct($propertyName); } }
    class ManyToOneAssociationField extends AssociationField { public function __construct(string $propertyName, protected string $storageName, string $referenceClass, string $referenceField = 'id') { parent::__construct($propertyName); } }
    class OneToOneAssociationField extends AssociationField { public function __construct(string $propertyName, protected string $storageName, string $referenceField, string $referenceClass) { parent::__construct($propertyName); } }
    class OneToManyAssociationField extends AssociationField { public function __construct(string $propertyName, string $referenceClass, string $referenceField, protected string $localField = 'id') { parent::__construct($propertyName); } }
    class ManyToManyAssociationField extends AssociationField { public function __construct(string $propertyName, private string $toManyDefinitionClass, string $mappingDefinition) { parent::__construct($propertyName); } }
    class ParentAssociationField extends ManyToOneAssociationField { public function __construct(string $referenceClass, string $referenceField = 'id') { parent::__construct('parent', 'parent_id', $referenceClass, $referenceField); } }
    class ChildrenAssociationField extends OneToManyAssociationField { public function __construct(string $referenceClass, string $propertyName = 'children') { parent::__construct($propertyName, $referenceClass, 'parent_id'); } }
}
namespace Shopware\Core\Framework\DataAbstractionLayer\Field\Flag { class Runtime {} class Required {} }
namespace Shopware\Core\Framework\DataAbstractionLayer\Attribute {
    #[\Attribute] class Field { public function __construct(public string $type) {} }
    #[\Attribute] class ManyToOne extends Field { public function __construct(public string $entity) {} }
    #[\Attribute] class OneToMany extends Field { public function __construct(public string $entity, public string $ref) {} }
    #[\Attribute] class CustomFields extends Field {}
    #[\Attribute] class PrimaryKey {}
}
namespace Shopware\Core\Framework\DataAbstractionLayer {
    class FieldCollection { public function add($field): void {} }
    abstract class EntityDefinition {
        abstract public function getEntityName(): string;
        public function getCollectionClass(): string { return EntityCollection::class; }
        public function getEntityClass(): string { return ArrayEntity::class; }
        protected function defaultFields(): array { return [(new Field\CreatedAtField())->addFlags(new Field\Flag\Required()), new Field\UpdatedAtField()]; }
        abstract protected function defineFields(): FieldCollection;
        protected function getBaseFields(): array { return []; }
    }
    abstract class MappingEntityDefinition extends EntityDefinition { protected function defaultFields(): array { return []; } }
    abstract class EntityTranslationDefinition extends EntityDefinition {
        protected function getParentDefinitionClass(): string { throw new \RuntimeException(); }
        protected function getBaseFields(): array {
            $name = $this->getParentDefinition()->getEntityName();
            return [
                (new Field\FkField($name . '_id', $base . 'Id', $name))->addFlags(new Field\Flag\Required()),
                new Field\FkField('language_id', 'languageId', 'language'),
                new Field\ManyToOneAssociationField($base, $name . '_id', $name, 'id'),
                new Field\ManyToOneAssociationField('language', 'language_id', 'language', 'id'),
            ];
        }
    }
    abstract class EntityExtension { public function extendFields(FieldCollection $collection): void {} abstract public function getEntityName(): string; }
    abstract class BulkEntityExtension { abstract public function collect(): \Generator; }
    class Entity {} class ArrayEntity extends Entity {} class EntityCollection {}
    trait EntityCustomFieldsTrait { #[Attribute\CustomFields] protected ?array $customFields = null; }
}
`

// catalogue is a product, its manufacturer and their media, as Shopware's
// core defines them, and a plugin's own entity.
var catalogue = map[string]string{
	"file:///vendor/fields.php": dalFieldStub,
	"file:///vendor/product.php": `<?php
namespace Shopware\Core\Content\Product;
use Shopware\Core\Framework\DataAbstractionLayer\EntityDefinition;
use Shopware\Core\Framework\DataAbstractionLayer\FieldCollection;
use Shopware\Core\Framework\DataAbstractionLayer\Field\{IdField, StringField, TranslatedField, JsonField, VersionField, ReferenceVersionField, ManyToOneAssociationField, OneToManyAssociationField, ParentAssociationField, ChildrenAssociationField, CustomFields};
use Shopware\Core\Framework\DataAbstractionLayer\Field\Flag\{Required, Runtime};
use Shopware\Core\Content\Media\MediaDefinition;
class ProductDefinition extends EntityDefinition {
    public const ENTITY_NAME = 'product';
    public function getEntityName(): string { return self::ENTITY_NAME; }
    public function getCollectionClass(): string { return ProductCollection::class; }
    public function getEntityClass(): string { return ProductEntity::class; }
    protected function defineFields(): FieldCollection {
        return new FieldCollection([
            (new IdField('id', 'id'))->addFlags(new Required()),
            new VersionField(),
            new ReferenceVersionField(ManufacturerDefinition::class),
            new ReferenceVersionField(MediaDefinition::class, 'cms_page_version_id'),
            (new StringField('product_number', 'productNumber'))->addFlags(new Required())->setDescription('x'),
            new TranslatedField('name'),
            new JsonField('price', 'price', [new StringField('net', 'net')]),
            (new JsonField('calculated', 'calculatedPrice'))->addFlags(new Required(), new Runtime(['price'])),
            new CustomFields(),
            new ParentAssociationField(self::class),
            new ChildrenAssociationField(self::class),
            new ManyToOneAssociationField('manufacturer', 'manufacturer_id', ManufacturerDefinition::class),
            new OneToManyAssociationField(propertyName: 'media', referenceField: 'product_id', referenceClass: MediaDefinition::class),
        ]);
    }
}
class ManufacturerDefinition extends EntityDefinition {
    public function getEntityName(): string { return 'product_manufacturer'; }
    public function getCollectionClass(): string { return ManufacturerCollection::class; }
    protected function defineFields(): FieldCollection {
        $fields = [new IdField('id', 'id'), new StringField('link', 'link'), new ManyToOneAssociationField('media', 'media_id', 'media')];
        if (FEATURE) { $fields[] = new OneToManyAssociationField('products', ProductDefinition::class, 'manufacturer_id'); }
        return new FieldCollection($fields);
    }
}
`,
	"file:///vendor/media.php": `<?php
namespace Shopware\Core\Content\Media;
use Shopware\Core\Framework\DataAbstractionLayer\Field\{IdField, StringField, ManyToOneAssociationField};
class MediaDefinition extends \Shopware\Core\Framework\DataAbstractionLayer\EntityDefinition {
    public function getEntityName(): string { return 'media'; }
    protected function defineFields(): \Shopware\Core\Framework\DataAbstractionLayer\FieldCollection {
        return new \Shopware\Core\Framework\DataAbstractionLayer\FieldCollection([
            new IdField('id', 'id'), new StringField('file_name', 'fileName'),
        ]);
    }
}
`,
}

func catalogueWith(t *testing.T, files map[string]string) (*symbols.Index, *Entities) {
	t.Helper()
	idx := symbols.NewIndex()
	for uri, src := range catalogue {
		idx.IndexFile(uri, src)
	}
	idx.IndexFile("file:///vendor/attribute.php", attributeStub)
	for uri, src := range files {
		idx.IndexFile(uri, src)
	}
	return idx, DiscoverEntities(idx)
}

func fieldNames(t *testing.T, entities *Entities, entity string) []string {
	t.Helper()
	e, ok := entities.Lookup(entity)
	if !ok {
		t.Fatalf("entity %s not found", entity)
	}
	var names []string
	for _, f := range entities.Fields(e) {
		names = append(names, f.Name)
	}
	slices.Sort(names)
	return names
}

func wantFields(t *testing.T, entities *Entities, entity, want string) {
	t.Helper()
	if got := strings.Join(fieldNames(t, entities, entity), " "); got != want {
		t.Errorf("fields of %s:\n got %s\nwant %s", entity, got, want)
	}
}

func field(t *testing.T, entities *Entities, entity, name string) Field {
	t.Helper()
	e, _ := entities.Lookup(entity)
	for _, f := range entities.Fields(e) {
		if f.Name == name {
			return f
		}
	}
	t.Fatalf("%s has no field %s", entity, name)
	return Field{}
}

// at is the text of src a field's range covers.
func at(src string, f Field) string {
	line := strings.Split(src, "\n")[f.Range.Start.Line]
	return line[f.Range.Start.Character:f.Range.End.Character]
}

func TestFieldsOfADefinition(t *testing.T) {
	_, entities := catalogueWith(t, nil)
	wantFields(t, entities, "product", "calculatedPrice children cmsPageVersionId createdAt customFields id manufacturer media name parent price productManufacturerVersionId productNumber updatedAt versionId")
	// Fields put in a variable, some of them under a condition.
	wantFields(t, entities, "product_manufacturer", "createdAt id link media products updatedAt")

	src := catalogue["file:///vendor/product.php"]
	for name, want := range map[string]string{
		"productNumber": "'productNumber'",
		"manufacturer":  "'manufacturer'",
		"media":         "'media'",
		"versionId":     "new VersionField()",
		"children":      "new ChildrenAssociationField(self::class)",
	} {
		if f := field(t, entities, "product", name); f.URI != "file:///vendor/product.php" || at(src, f) != want {
			t.Errorf("%s is at %s %q, want %q", name, f.URI, at(src, f), want)
		}
	}
	if f := field(t, entities, "product", "createdAt"); f.URI != "file:///vendor/fields.php" {
		t.Errorf("createdAt is at %s, want EntityDefinition", f.URI)
	}
	for name, want := range map[string][2]bool{ // association, runtime
		"manufacturer": {true, false}, "media": {true, false}, "parent": {true, false},
		"name": {false, false}, "calculatedPrice": {false, true}, "productNumber": {false, false},
	} {
		if f := field(t, entities, "product", name); f.Association != want[0] || f.Runtime != want[1] {
			t.Errorf("%s = %+v, want association %v and runtime %v", name, f, want[0], want[1])
		}
	}
	if f := field(t, entities, "product", "manufacturer"); f.Type != "ManyToOneAssociationField" {
		t.Errorf("manufacturer's type is %q", f.Type)
	}
}

// Each association leads to the entity it references, by definition class
// or by entity name.
func TestAssociationTargets(t *testing.T) {
	_, entities := catalogueWith(t, nil)
	for path, want := range map[string]string{
		"product.manufacturer": "product_manufacturer", "product.media": "media", "product.parent": "product",
		"product.children": "product", "product_manufacturer.media": "media", "product_manufacturer.products": "product",
	} {
		entity, name, _ := strings.Cut(path, ".")
		if target, ok := entities.Target(field(t, entities, entity, name)); !ok || target.Name != want {
			t.Errorf("%s leads to %q, %v, want %s", path, target.Name, ok, want)
		}
	}
	if target, ok := entities.Target(field(t, entities, "product", "name")); ok {
		t.Errorf("a plain field leads to %+v", target)
	}
}

func TestFieldsFromParentsTraitsAndExtensions(t *testing.T) {
	_, entities := catalogueWith(t, map[string]string{
		"file:///plugin/definitions.php": `<?php
namespace Swag;
use Shopware\Core\Framework\DataAbstractionLayer\{EntityDefinition, MappingEntityDefinition, FieldCollection};
use Shopware\Core\Framework\DataAbstractionLayer\Field\{StringField, EmailField, FkField, IdField};
use Shopware\Core\Content\Product\ProductDefinition;
class SwagField extends StringField { public function __construct(string $label) { parent::__construct('swag_' . $label, $label); } }
class FixedField extends SwagField { public function __construct() { parent::__construct('fixed'); } }
abstract class BaseDefinition extends EntityDefinition {
    protected function defineFields(): FieldCollection { return new FieldCollection([new IdField('id', 'id')]); }
}
class ExampleDefinition extends BaseDefinition {
    public const FIELD = 'fromConstant';
    public function getEntityName(): string { return 'swag_example'; }
    protected function defineFields(): FieldCollection {
        $fields = parent::defineFields();
        $fields->add(new SwagField('own'));
        $fields->add(new FixedField());
        $fields->add(new EmailField('x', self::FIELD));
        $fields->add(new StringField('x', $computed));
        $fields->add(new UnknownField('x', 'unknown'));
        return $fields;
    }
    protected function getBaseFields(): array { return [new StringField('b', 'base')]; }
}
class PlainDefinition extends BaseDefinition { public function getEntityName(): string { return 'swag_plain'; } }
class MapDefinition extends MappingEntityDefinition {
    public function getEntityName(): string { return 'swag_map'; }
    protected function defineFields(): FieldCollection { return new FieldCollection([new FkField('product_id', 'productId', ProductDefinition::class)]); }
}
class ProductExtension extends \Shopware\Core\Framework\DataAbstractionLayer\EntityExtension {
    public function getEntityName(): string { return ProductDefinition::ENTITY_NAME; }
    public function extendFields(FieldCollection $collection): void {
        $collection->add(new \Shopware\Core\Framework\DataAbstractionLayer\Field\OneToOneAssociationField('swagExample', 'id', 'product_id', ExampleDefinition::class));
    }
}
// Before 6.7 an extension named the definition it extends.
class MediaExtension extends \Shopware\Core\Framework\DataAbstractionLayer\EntityExtension {
    public function getDefinitionClass(): string { return \Shopware\Core\Content\Media\MediaDefinition::class; }
    public function extendFields(FieldCollection $collection): void { $collection->add(new StringField('x', 'swagOld')); }
}
class Bulk extends \Shopware\Core\Framework\DataAbstractionLayer\BulkEntityExtension {
    public function collect(): \Generator {
        yield 'media' => [new StringField('x', 'swagBulk')];
        yield ProductDefinition::ENTITY_NAME => [new StringField('x', 'swagBulk')];
        yield $unknown => [new StringField('x', 'nowhere')];
    }
}
`,
		// shopware/core ships its tests, whose extensions extend nothing in
		// a real application.
		"file:///vendor/test.php": `<?php
namespace Shopware\Core\Framework\Test\Fixture;
class ProductExtension extends \Shopware\Core\Framework\DataAbstractionLayer\EntityExtension {
    public function getEntityName(): string { return 'media'; }
    public function extendFields($c): void { $c->add(new \Shopware\Core\Framework\DataAbstractionLayer\Field\StringField('x', 'onlyInTests')); }
}
`,
		"file:///plugin/attribute.php": `<?php
namespace Swag\Attr;
use Shopware\Core\Framework\DataAbstractionLayer\Attribute\{Entity as EntityAttribute, Field, ManyToOne, OneToMany, PrimaryKey};
use Shopware\Core\Framework\DataAbstractionLayer\{Entity, EntityCustomFieldsTrait};
use Shopware\Core\Content\Product\ProductDefinition;
abstract class Base extends Entity { #[Field('string')] public string $inherited; }
#[EntityAttribute('swag_attr')]
class AttrEntity extends Base {
    use EntityCustomFieldsTrait;
    #[PrimaryKey] #[Field(type: 'uuid')] public string $id;
    #[ManyToOne(entity: ProductDefinition::ENTITY_NAME)] public ?object $product = null;
    #[OneToMany('swag_example', ref: 'attr_id')] public ?array $examples = null;
    #[PrimaryKey] public string $keyOnly;
    public string $plain;
}
`,
	})
	wantFields(t, entities, "swag_example", "base createdAt fixed fromConstant id own updatedAt")
	wantFields(t, entities, "swag_plain", "createdAt id updatedAt")
	wantFields(t, entities, "swag_map", "productId")
	wantFields(t, entities, "swag_attr", "createdAt customFields examples id inherited product updatedAt")
	wantFields(t, entities, "media", "createdAt fileName id swagBulk swagOld updatedAt")
	if target, _ := entities.Target(field(t, entities, "product", "swagExample")); target.Name != "swag_example" {
		t.Errorf("the extension's association leads to %q", target.Name)
	}
	field(t, entities, "product", "swagBulk")
	if target, _ := entities.Target(field(t, entities, "swag_attr", "product")); target.Name != "product" {
		t.Errorf("the attribute entity's association leads to %q", target.Name)
	}
	if target, _ := entities.Target(field(t, entities, "swag_attr", "examples")); target.Name != "swag_example" {
		t.Errorf("the attribute entity's list leads to %q", target.Name)
	}
	if f := field(t, entities, "swag_attr", "id"); f.Range.Start.Line != 9 || f.Type != "Field" {
		t.Errorf("the attribute field is %+v", f)
	}
}

// A translation definition's base fields are named after the entity it
// translates, whose definition it names.
func TestFieldsOfATranslation(t *testing.T) {
	const uri = "file:///plugin/translation.php"
	const src = `<?php
namespace Swag;
use Shopware\Core\Framework\DataAbstractionLayer\{EntityTranslationDefinition, FieldCollection};
use Shopware\Core\Framework\DataAbstractionLayer\Field\StringField;
use Shopware\Core\Content\Product\ManufacturerDefinition;
class ManufacturerTranslationDefinition extends EntityTranslationDefinition {
    public function getEntityName(): string { return 'product_manufacturer_translation'; }
    protected function getParentDefinitionClass(): string { return ManufacturerDefinition::class; }
    protected function defineFields(): FieldCollection { return new FieldCollection([new StringField('name', 'name')]); }
}
class LostTranslationDefinition extends EntityTranslationDefinition {
    public function getEntityName(): string { return 'swag_lost_translation'; }
    protected function getParentDefinitionClass(): string { return UnknownDefinition::class; }
}
`
	_, entities := catalogueWith(t, map[string]string{uri: src})
	wantFields(t, entities, "product_manufacturer_translation", "createdAt language languageId name productManufacturer productManufacturerId updatedAt")
	parent := field(t, entities, "product_manufacturer_translation", "productManufacturer")
	if target, _ := entities.Target(parent); target.Name != "product_manufacturer" || at(src, parent) != "ManufacturerDefinition::class" {
		t.Errorf("productManufacturer leads to %q and is at %q", target.Name, at(src, parent))
	}
	wantFields(t, entities, "swag_lost_translation", "createdAt language languageId updatedAt")
}

// Editing or deleting a definition, a parent of one or an extension changes
// the fields, reading that file only.
func TestFieldsFollowEdits(t *testing.T) {
	const base = "file:///plugin/base.php"
	baseWith := func(name string) string {
		return `<?php
namespace Swag;
abstract class BaseDefinition extends \Shopware\Core\Framework\DataAbstractionLayer\EntityDefinition {
    protected function defineFields(): X { return new X([new \Shopware\Core\Framework\DataAbstractionLayer\Field\StringField('x', '` + name + `')]); }
}
`
	}
	const ext = "file:///plugin/ext.php"
	idx, entities := catalogueWith(t, map[string]string{
		base: baseWith("before"),
		"file:///plugin/example.php": `<?php
namespace Swag;
class ExampleDefinition extends BaseDefinition { public function getEntityName(): string { return 'swag_example'; } }
`,
		ext: `<?php
namespace Swag;
class Ext extends \Shopware\Core\Framework\DataAbstractionLayer\EntityExtension {
    public function getEntityName(): string { return 'swag_example'; }
    public function extendFields($c): void { $c->add(new \Shopware\Core\Framework\DataAbstractionLayer\Field\StringField('x', 'extended')); }
}
`,
	})
	wantFields(t, entities, "swag_example", "before createdAt extended updatedAt")
	idx.IndexFile(base, baseWith("after"))
	entities.UpdateFile(idx, base)
	wantFields(t, entities, "swag_example", "after createdAt extended updatedAt")
	idx.RemoveFile(ext)
	entities.UpdateFile(idx, ext)
	wantFields(t, entities, "swag_example", "after createdAt updatedAt")
	idx.RemoveFile(base)
	entities.UpdateFile(idx, base)
	wantFields(t, entities, "swag_example", "")

	const media = "file:///vendor/media.php"
	idx.RemoveFile(media)
	entities.UpdateFile(idx, media)
	if target, ok := entities.Target(field(t, entities, "product", "media")); ok {
		t.Errorf("a deleted definition is still led to: %+v", target)
	}
}

// Field finds one field wherever it is declared: the class, a parent, a
// trait or an extension.
func TestFieldByName(t *testing.T) {
	const extended = "file:///plugin/extended.php"
	_, entities := catalogueWith(t, map[string]string{
		extended: `<?php
namespace Swag;
use Shopware\Core\Framework\DataAbstractionLayer\Attribute\{Entity as EntityAttribute, Field};
use Shopware\Core\Framework\DataAbstractionLayer\{Entity, EntityCustomFieldsTrait, EntityExtension, FieldCollection};
use Shopware\Core\Framework\DataAbstractionLayer\Field\StringField;
abstract class Base extends Entity { #[Field('string')] public string $inherited; }
#[EntityAttribute('swag_attr')]
class AttrEntity extends Base { use EntityCustomFieldsTrait; #[Field('string')] public string $own; }
class AttrExtension extends EntityExtension {
    public function getEntityName(): string { return 'swag_attr'; }
    public function extendFields(FieldCollection $c): void { $c->add(new StringField('x', 'extended')); }
}
`,
	})
	attr, _ := entities.Lookup("swag_attr")
	for name, uri := range map[string]string{
		"own": extended, "inherited": extended, "extended": extended,
		"customFields": "file:///vendor/fields.php", "createdAt": "file:///vendor/fields.php", "nothing": "",
	} {
		if f, ok := entities.Field(attr, name); ok != (uri != "") || f.URI != uri {
			t.Errorf("%s = %+v, %v, want it in %q", name, f, ok, uri)
		}
	}
}

// A class several entities share stands for none of them.
func TestEntityOfASharedClass(t *testing.T) {
	const second = "file:///plugin/second.php"
	definition := func(class, name string) string {
		return `<?php
namespace Swag;
class ` + class + ` extends \Shopware\Core\Framework\DataAbstractionLayer\EntityDefinition {
    public function getEntityName(): string { return '` + name + `'; }
    public function getCollectionClass(): string { return SharedCollection::class; }
}
`
	}
	idx, entities := catalogueWith(t, map[string]string{
		"file:///plugin/first.php": definition("First", "swag_first"),
		second:                     definition("Second", "swag_second"),
	})
	if e, ok := entities.OfClass(`Swag\SharedCollection`); ok {
		t.Errorf("the shared collection stands for %s", e.Name)
	}
	idx.RemoveFile(second)
	entities.UpdateFile(idx, second)
	if e, _ := entities.OfClass(`\swag\sharedcollection`); e.Name != "" {
		t.Errorf("a name with a leading backslash was looked up: %s", e.Name)
	}
	if e, _ := entities.OfClass(`swag\sharedcollection`); e.Name != "swag_first" {
		t.Errorf("once one is deleted, it stands for %q", e.Name)
	}
}

// Fields written in ways this can't read are left out, and the rest are
// still found.
func TestFieldsThatCannotBeRead(t *testing.T) {
	_, entities := catalogueWith(t, map[string]string{"file:///plugin/odd.php": `<?php
namespace Swag;
use Shopware\Core\Framework\DataAbstractionLayer\{EntityDefinition, EntityExtension, FieldCollection};
use Shopware\Core\Framework\DataAbstractionLayer\Field\{Field, StringField, ReferenceVersionField, ManyToOneAssociationField, ParentAssociationField};
class SilentField extends StringField { public function __construct($x) {} }
class CallsNoneField extends StringField { public function __construct($x) { $this->x = $x; } }
class NamelessField extends StringField { public function __construct() { parent::__construct('x'); } }
class ComputedField extends StringField { public function __construct($x) { parent::__construct('x', strtolower($x)); } }
class OwnerField extends ManyToOneAssociationField { public function __construct() { parent::__construct('owner', 'owner_id', \Swag\OddDefinition::class); } }
class OddDefinition extends EntityDefinition {
    public function getEntityName(): string { return 'swag_odd'; }
    protected function defineFields(): FieldCollection {
        return new FieldCollection([
            new SilentField('a'), new CallsNoneField('b'), new NamelessField(), new ComputedField('c'),
            new ReferenceVersionField(UnknownDefinition::class),
            new ReferenceVersionField(OddDefinition::class, $computed),
            new ReferenceVersionField('product'),
            new StringField, new StringField(...$args), new $class('x', 'y'),
            (new StringField('kept', 'kept'))->addFlags,
            new ManyToOneAssociationField('lost', 'lost_id'),
            new OwnerField(),
            (new StringField('last', 'last'))->addFlags(...$flags),
        ]);
    }
}
class NowhereExtension extends EntityExtension {
    public function extendFields(FieldCollection $c): void { $c->add(new StringField('x', 'nowhere')); }
}
class EmptyExtension extends EntityExtension { public function getEntityName(): string { return 'swag_odd'; } }
`})
	wantFields(t, entities, "swag_odd", "createdAt kept last lost owner productVersionId updatedAt")
	if target, ok := entities.Target(field(t, entities, "swag_odd", "lost")); ok {
		t.Errorf("an association without a reference leads to %s", target.Name)
	}
	if target, _ := entities.Target(field(t, entities, "swag_odd", "owner")); target.Name != "swag_odd" {
		t.Errorf("a field class's own reference leads to %q", target.Name)
	}
}

// A definition that extends itself, through another class, ends.
func TestFieldsOfACycle(t *testing.T) {
	_, entities := catalogueWith(t, nil)
	entities.mu.Lock()
	entities.classes[`swag\a`] = classFields{parent: `Swag\B`}
	entities.classes[`swag\b`] = classFields{parent: `Swag\A`}
	entities.mu.Unlock()
	if fields := entities.Fields(Entity{Name: "loop", Definition: `Swag\A`}); len(fields) != 0 {
		t.Errorf("fields = %+v", fields)
	}
}
