package completion

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/container"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const (
	shopwareProductURI = "file:///vendor/product.php"
	shopwareFinderURI  = "file:///plugin/finder.php"
)

const shopwareProductDefinitions = `<?php
namespace Shopware\Core\Content\Product;
use Shopware\Core\Framework\DataAbstractionLayer\{EntityDefinition, FieldCollection};
use Shopware\Core\Framework\DataAbstractionLayer\Field\{StringField, ManyToOneAssociationField};
class ProductCollection {}
class ProductDefinition extends EntityDefinition {
    public function getEntityName(): string { return 'product'; }
    public function getCollectionClass(): string { return ProductCollection::class; }
    protected function defineFields(): FieldCollection {
        return new FieldCollection([
            new StringField('product_number', 'productNumber'),
            new ManyToOneAssociationField('manufacturer', 'manufacturer_id', ManufacturerDefinition::class),
        ]);
    }
}
class ManufacturerDefinition extends EntityDefinition {
    public function getEntityName(): string { return 'product_manufacturer'; }
    protected function defineFields(): FieldCollection {
        return new FieldCollection([new StringField('link', 'link'), new ManyToOneAssociationField('product', 'product_id', 'product')]);
    }
}
`

const shopwareFinderHead = `<?php
namespace Swag;
use Shopware\Core\Framework\DataAbstractionLayer\EntityRepository;
use Shopware\Core\Framework\DataAbstractionLayer\Search\{Criteria, EqualsFilter};
class Finder {
    /** @param EntityRepository<\Shopware\Core\Content\Product\ProductCollection> $products */
    public function __construct(private EntityRepository $products) {}
    public function run($context): void {
        $criteria = new Criteria();
        $this->products->search($criteria, $context);
`

// shopwareFields indexes a product and its manufacturer, and a class whose
// method, with body in it, searches products with $criteria.
func shopwareFields(t testing.TB, body string) (idx *symbols.Index, ca *container.ContainerAnalyzer, src string) {
	t.Helper()
	idx = symbols.NewIndex()
	idx.IndexFile("file:///vendor/dal.php", `<?php
namespace Shopware\Core\Framework\DataAbstractionLayer {
    class FieldCollection {}
    abstract class EntityDefinition {}
    /** @template T */
    class EntityRepository { public function search($criteria, $context) {} }
}
namespace Shopware\Core\Framework\DataAbstractionLayer\Field {
    abstract class Field {}
    abstract class AssociationField extends Field {}
    class StringField extends Field { public function __construct(string $storageName, string $propertyName) {} }
    class ManyToOneAssociationField extends AssociationField { public function __construct(string $propertyName, string $storageName, string $referenceClass) {} }
}
namespace Shopware\Core\Framework\DataAbstractionLayer\Search {
    class Criteria { public function addAssociation(string $path): self {} public function addFilter(...$f): self {} }
    class EqualsFilter extends Filter\Filter { public function __construct(string $field, $value) {} }
}
namespace Shopware\Core\Framework\DataAbstractionLayer\Search\Filter { abstract class Filter {} }
`)
	idx.IndexFile(shopwareProductURI, shopwareProductDefinitions)
	src = shopwareFinderHead + body + "\n    }\n}\n"
	idx.IndexFile(shopwareFinderURI, src)
	ca = container.NewContainerAnalyzer(idx, t.TempDir(), "shopware")
	ca.ScanShopwareEntities()
	return idx, ca, src
}
