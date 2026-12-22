package container

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/framework/shopware"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/token"
)

// shopwareDAL is Shopware 6.7's DAL as far as repositories go, with the
// PHPDoc it types them with.
var shopwareDAL = map[string]string{
	"vendor/shopware/core/Framework/Struct/Collection.php": `<?php
namespace Shopware\Core\Framework\Struct;
/**
 * @template TElement
 * @template TKey of array-key = array-key
 * @implements \IteratorAggregate<TKey, TElement>
 */
abstract class Collection implements \IteratorAggregate {
    /** @return TElement|null */
    public function get($key) {}
    /** @return TElement|null */
    public function first() {}
    public function getIterator(): \Traversable {}
}
`,
	"vendor/shopware/core/Framework/DataAbstractionLayer/DAL.php": `<?php
namespace Shopware\Core\Framework\DataAbstractionLayer;
use Shopware\Core\Framework\Struct\Collection;
use Shopware\Core\Framework\DataAbstractionLayer\Search\EntitySearchResult;
use Shopware\Core\Framework\DataAbstractionLayer\Search\IdSearchResult;
class Entity {}
class ArrayEntity extends Entity {}
/**
 * @template TElement of Entity
 * @extends Collection<TElement, string>
 */
class EntityCollection extends Collection {}
abstract class EntityDefinition {
    abstract public function getEntityName(): string;
    public function getCollectionClass(): string { return EntityCollection::class; }
    public function getEntityClass(): string { return ArrayEntity::class; }
}
/**
 * @template TEntityCollection of EntityCollection
 */
class EntityRepository {
    /** @return EntitySearchResult<TEntityCollection> */
    public function search($criteria, $context): EntitySearchResult {}
    public function searchIds($criteria, $context): IdSearchResult {}
}
`,
	"vendor/shopware/core/Framework/DataAbstractionLayer/Search/EntitySearchResult.php": `<?php
namespace Shopware\Core\Framework\DataAbstractionLayer\Search;
use Shopware\Core\Framework\DataAbstractionLayer\EntityCollection;
/**
 * @template TEntityCollection of EntityCollection
 * @phpstan-type TElement template-type<TEntityCollection, EntityCollection, 'TElement'>
 * @extends EntityCollection<TElement>
 */
class EntitySearchResult extends EntityCollection {
    /** @return TEntityCollection */
    public function getEntities(): EntityCollection {}
}
class IdSearchResult { public function getIds(): array {} }
`,
	"vendor/shopware/core/Framework/DataAbstractionLayer/Attribute/Entity.php": `<?php
namespace Shopware\Core\Framework\DataAbstractionLayer\Attribute;
#[\Attribute(\Attribute::TARGET_CLASS)]
final class Entity { public function __construct(public string $name, public ?string $parent = null, public ?string $since = null, public string $collectionClass = '') {} }
`,
	"vendor/shopware/core/Content/Product/ProductDefinition.php": `<?php
namespace Shopware\Core\Content\Product;
use Shopware\Core\Framework\DataAbstractionLayer\EntityDefinition;
use Shopware\Core\Framework\DataAbstractionLayer\EntityCollection;
use Shopware\Core\Framework\DataAbstractionLayer\Entity;
class ProductDefinition extends EntityDefinition {
    final public const ENTITY_NAME = 'product';
    public function getEntityName(): string { return self::ENTITY_NAME; }
    public function getCollectionClass(): string { return ProductCollection::class; }
    public function getEntityClass(): string { return ProductEntity::class; }
}
class ProductEntity extends Entity { public function getName(): ?string {} }
/**
 * @template TElement of ProductEntity = ProductEntity
 * @extends EntityCollection<TElement>
 */
class ProductCollection extends EntityCollection {}
`,
	"vendor/symfony/Autowire.php": `<?php
namespace Symfony\Component\DependencyInjection\Attribute;
#[\Attribute(\Attribute::TARGET_PARAMETER)]
class Autowire { public function __construct(string|array|null $value = null, ?string $service = null) {} }
`,
	"vendor/psr/ContainerInterface.php": `<?php
namespace Psr\Container;
interface ContainerInterface { public function get(string $id); }
`,
}

// The plugin's own entities: a definition that keeps the generic
// EntityCollection, and an #[Entity] class with a collection of its own.
var swagPlugin = map[string]string{
	"custom/plugins/SwagExample/composer.json": `{"name":"swag/example","type":"shopware-platform-plugin","extra":{"shopware-plugin-class":"Swag\\Example\\SwagExample"}}`,
	"custom/plugins/SwagExample/src/SwagExample.php": `<?php
namespace Swag\Example;
class SwagExample {}
`,
	"custom/plugins/SwagExample/src/Entity/ExampleDefinition.php": `<?php
namespace Swag\Example\Entity;
use Shopware\Core\Framework\DataAbstractionLayer\EntityDefinition;
use Shopware\Core\Framework\DataAbstractionLayer\Entity;
class ExampleDefinition extends EntityDefinition {
    public function getEntityName(): string { return 'swag_example'; }
    public function getEntityClass(): string { return ExampleEntity::class; }
}
class ExampleEntity extends Entity { public function getLabel(): string {} }
`,
	"custom/plugins/SwagExample/src/Entity/TagEntity.php": `<?php
namespace Swag\Example\Entity;
use Shopware\Core\Framework\DataAbstractionLayer\Attribute\Entity as EntityAttribute;
use Shopware\Core\Framework\DataAbstractionLayer\Entity;
use Shopware\Core\Framework\DataAbstractionLayer\EntityCollection;
#[EntityAttribute('swag_tag', collectionClass: TagCollection::class)]
class TagEntity extends Entity { public function getColor(): string {} }
/** @extends EntityCollection<TagEntity> */
class TagCollection extends EntityCollection {}
`,
	// Services the plugin's services.xml wires repositories into.
	"custom/plugins/SwagExample/src/Resources/config/services.xml": `<?xml version="1.0" ?>
<container xmlns="http://symfony.com/schema/dic/services">
    <services>
        <service id="Swag\Example\Service\Exporter">
            <argument type="service" id="logger"/>
            <argument type="service" id="product.repository"/>
            <argument key="$tags" type="service" id="swag_tag.repository"/>
        </service>
    </services>
</container>
`,
	"custom/plugins/SwagExample/src/Service/Exporter.php": `<?php
namespace Swag\Example\Service;
use Shopware\Core\Framework\DataAbstractionLayer\EntityRepository;
class Exporter {
    public function __construct(
        private $logger,
        private EntityRepository $products,
        private EntityRepository $tags,
    ) {}
    public function run($criteria, $context) {
        $x = $this->products->search($criteria, $context)->first();
        $x;
        $x = $this->tags->search($criteria, $context)->first();
        $x;
    }
}
`,
}

// shopwareShop writes a shop with Shopware's DAL, the plugin, and the
// files given, indexes their PHP and analyzes the container.
func shopwareShop(t testing.TB, files map[string]string) (*ContainerAnalyzer, *symbols.Index, map[string]string) {
	t.Helper()
	root := t.TempDir()
	writeProjectFile(t, root, "composer.json", `{"require":{"shopware/core":"~6.7.0"}}`)
	writeProjectFile(t, root, "config/bundles.php", "<?php\nreturn [];\n")
	idx := symbols.NewIndex()
	uris := make(map[string]string)
	for _, set := range []map[string]string{shopwareDAL, swagPlugin, files} {
		for rel, src := range set {
			path := writeProjectFile(t, root, rel, src)
			if strings.HasSuffix(rel, ".php") && !strings.HasPrefix(rel, "config/") {
				uris[rel] = symbols.PathToURI(path)
				idx.IndexFile(uris[rel], src)
			}
		}
	}
	ca := NewContainerAnalyzer(idx, root, "shopware")
	if err := ca.Analyze(); err != nil {
		t.Fatal(err)
	}
	ca.ScanShopwareEntities()
	return ca, idx, uris
}

// typeAt is the type of $x where src reads it at line (0-based).
func typeAt(e *resolve.Engine, src string, line int) string {
	return e.Resolver().ResolveVariableTypeTyped("$x", resolve.SplitLines(src), textpos.Position{Line: line, Character: 1}, parser.ParseFile(src, token.Latest)).FullString()
}

func TestShopwareRepositoryServices(t *testing.T) {
	ca, idx, uris := shopwareShop(t, nil)
	tests := map[string]string{
		"product.repository":      `Shopware\Core\Content\Product\ProductCollection`,
		"swag_example.repository": `Shopware\Core\Framework\DataAbstractionLayer\EntityCollection<Swag\Example\Entity\ExampleEntity>`,
		"swag_tag.repository":     `Swag\Example\Entity\TagCollection`,
	}
	bindings := ca.GetBindings()
	for id, collection := range tests {
		b := ca.ResolveDependency(id)
		if b == nil || b.Concrete != shopware.EntityRepositoryClass || len(b.TypeArgs) != 1 || b.TypeArgs[0] != collection {
			t.Errorf("%s = %+v, want EntityRepository<%s>", id, b, collection)
		}
		// Ids complete, and go to the entity's definition.
		if _, ok := bindings[id]; !ok {
			t.Errorf("%s is not among the bindings", id)
		}
	}
	if b := ca.LookupBinding("product.repository"); b == nil || b.DefinitionURI != uris["vendor/shopware/core/Content/Product/ProductDefinition.php"] {
		t.Errorf("product.repository is defined at %+v", b)
	}
	if b := ca.LookupBinding("swag_tag.repository"); b == nil || b.DefinitionURI != uris["custom/plugins/SwagExample/src/Entity/TagEntity.php"] || b.Definition.Start.Line != 6 {
		t.Errorf("swag_tag.repository is defined at %+v", b)
	}
	if b := ca.ResolveDependency("nothing.repository"); b != nil {
		t.Errorf("nothing.repository = %+v", b)
	}

	// $container->get() gives the typed repository.
	e := NewEngine(idx, ca)
	for code, want := range map[string]string{
		"$x = $c->get('product.repository');":                                         `Shopware\Core\Framework\DataAbstractionLayer\EntityRepository<Shopware\Core\Content\Product\ProductCollection>`,
		"$x = $c->get('product.repository')->search($a, $b);":                         `Shopware\Core\Framework\DataAbstractionLayer\Search\EntitySearchResult<Shopware\Core\Content\Product\ProductCollection>`,
		"$x = $c->get('product.repository')->search($a, $b)->first();":                `?Shopware\Core\Content\Product\ProductEntity`,
		"$x = $c->get('product.repository')->search($a, $b)->get('id');":              `?Shopware\Core\Content\Product\ProductEntity`,
		"$x = $c->get('product.repository')->search($a, $b)->getEntities()->first();": `?Shopware\Core\Content\Product\ProductEntity`,
		"foreach ($c->get('product.repository')->search($a, $b) as $x) {}":            `Shopware\Core\Content\Product\ProductEntity`,
		"$x = $c->get('product.repository')->searchIds($a, $b);":                      `Shopware\Core\Framework\DataAbstractionLayer\Search\IdSearchResult`,
		"$x = $c->get('swag_example.repository')->search($a, $b)->first();":           `?Swag\Example\Entity\ExampleEntity`,
		"$x = $c->get('swag_tag.repository')->search($a, $b)->first();":               `?Swag\Example\Entity\TagEntity`,
	} {
		src := "<?php\nfunction f(\\Psr\\Container\\ContainerInterface $c) {\n" + code + "\n$x;\n}\n"
		if got := typeAt(e, src, 3); got != want {
			t.Errorf("%s\n  $x = %q\n want %q", code, got, want)
		}
	}
}

// A Symfony project knows no entity repositories, and a repository the
// configuration defines with a class of its own keeps it.
func TestShopwareRepositoriesOnlyInShopware(t *testing.T) {
	ca, idx, _ := shopwareShop(t, map[string]string{
		"config/services.yaml": "services:\n    swag_example.repository:\n        class: Swag\\Example\\CustomRepository\n    app.products: '@product.repository'\n    swag_tag.repository:\n        class: Shopware\\Core\\Framework\\DataAbstractionLayer\\EntityRepository\n    app.tags: '@swag_tag.repository'\n    app.examples: '@swag_example.repository'\n",
	})
	if got := concreteOf(ca, "swag_example.repository"); got != `Swag\Example\CustomRepository` {
		t.Errorf("a configured repository class became %q", got)
	}
	if b := ca.GetBindings()["swag_example.repository"]; b == nil || b.Concrete != `Swag\Example\CustomRepository` {
		t.Errorf("the bindings list swag_example.repository as %+v", b)
	}
	// An alias of a repository is the repository: one only the DAL
	// registers, one configured as a plain EntityRepository, and one
	// configured with a class of its own.
	for alias, want := range map[string]string{
		"app.products": `Shopware\Core\Content\Product\ProductCollection`,
		"app.tags":     `Swag\Example\Entity\TagCollection`,
	} {
		if b := ca.ResolveDependency(alias); b == nil || len(b.TypeArgs) != 1 || b.TypeArgs[0] != want {
			t.Errorf("%s = %+v, want a repository of %s", alias, b, want)
		}
	}
	if got := concreteOf(ca, "app.examples"); got != `Swag\Example\CustomRepository` {
		t.Errorf("app.examples became %q", got)
	}
	plain := NewContainerAnalyzer(idx, ca.RootPath(), "symfony")
	plain.ScanShopwareEntities()
	plain.UpdateShopwareEntities(symbols.PathToURI(ca.RootPath() + "/vendor/shopware/core/Content/Product/ProductDefinition.php"))
	if b := plain.ResolveDependency("product.repository"); b != nil {
		t.Errorf("a Symfony app found product.repository = %+v", b)
	}
}

// An edited plugin definition rebinds its repository.
func TestShopwareRepositoryFollowsItsDefinition(t *testing.T) {
	ca, idx, uris := shopwareShop(t, nil)
	uri := uris["custom/plugins/SwagExample/src/Entity/ExampleDefinition.php"]
	idx.IndexFile(uri, strings.Replace(swagPlugin["custom/plugins/SwagExample/src/Entity/ExampleDefinition.php"], "'swag_example'", "'swag_renamed'", 1))
	ca.UpdateShopwareEntities(uri)
	if b := ca.ResolveDependency("swag_example.repository"); b != nil {
		t.Errorf("swag_example.repository kept after the rename: %+v", b)
	}
	if b := ca.ResolveDependency("swag_renamed.repository"); b == nil {
		t.Error("swag_renamed.repository not bound after the rename")
	}
}

func TestShopwareEntitiesOnlyInShopware(t *testing.T) {
	idx := symbols.NewIndex()
	if NewContainerAnalyzer(idx, "", "shopware").ShopwareEntities() == nil {
		t.Error("a Shopware project has no entities")
	}
	if NewContainerAnalyzer(idx, "", "symfony").ShopwareEntities() != nil || (*ContainerAnalyzer)(nil).ShopwareEntities() != nil {
		t.Error("another project has Shopware entities")
	}
}
