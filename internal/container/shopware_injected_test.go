package container

import "testing"

// A repository injected through #[Autowire] or the service configuration
// types the property the constructor promotes it to.
func TestShopwareInjectedRepositories(t *testing.T) {
	const autowired = `<?php
namespace Swag\Example\Service;
use Shopware\Core\Framework\DataAbstractionLayer\EntityRepository;
use Symfony\Component\DependencyInjection\Attribute\Autowire;
class Finder {
    public function __construct(
        #[Autowire(service: 'product.repository')] private EntityRepository $productRepository,
        #[Autowire('@swag_example.repository')] private EntityRepository $examples,
        /** @var EntityRepository<\Swag\Example\Entity\TagCollection> */
        #[Autowire(service: 'product.repository')] private EntityRepository $documented,
        #[Autowire(service: 'product.repository')] private \Countable $unrelated,
        #[Autowire(service: 'logger')] private EntityRepository $notARepository,
        /** @var EntityRepository */
        #[Autowire(service: 'product.repository')] private EntityRepository $plainVar,
    ) {}
    public function run($criteria, $context) {
        $x = $this->productRepository->search($criteria, $context)->first();
        $x;
        $x = $this->examples->search($criteria, $context)->first();
        $x;
        $x = $this->documented;
        $x;
        $x = $this->unrelated;
        $x;
        $x = $this->notARepository;
        $x;
        $x = $this->plainVar->search($criteria, $context)->first();
        $x;
    }
}
`
	const configured = `<?php
namespace App\Service;
use Shopware\Core\Framework\DataAbstractionLayer\EntityRepository;
class Importer {
    public function __construct(private EntityRepository $first, private EntityRepository $second) {}
    public function run($criteria, $context) {
        $x = $this->first->search($criteria, $context)->first();
        $x;
        $x = $this->second->search($criteria, $context)->first();
        $x;
    }
}
`
	// As FroshTools' commands: the constructor's @param gives the promoted
	// property its type arguments.
	const documented = `<?php
namespace Swag\Example\Command;
use Shopware\Core\Framework\DataAbstractionLayer\EntityRepository;
use Swag\Example\Entity\TagCollection;
class TagCheck {
    /**
     * @param EntityRepository<TagCollection> $tagRepository
     */
    public function __construct(
        private readonly EntityRepository $tagRepository,
    ) {}
    public function run($criteria, $context) {
        $x = $this->tagRepository->search($criteria, $context)->getEntities()->first();
        $x;
    }
}
`
	// As SwagPayPal's webhook handlers: a first argument the parent class
	// keeps, and the repository third in the configuration's args().
	const handler = `<?php
namespace App\Webhook;
use Shopware\Core\Framework\DataAbstractionLayer\EntityRepository;
abstract class AbstractHandler {
    public function __construct(EntityRepository $orders, object $stateHandler) {}
}
class TokenDeleted extends AbstractHandler {
    public function __construct(
        EntityRepository $orders,
        object $stateHandler,
        private readonly EntityRepository $tokenRepository,
    ) {
        parent::__construct($orders, $stateHandler);
    }
    public function run($criteria, $context) {
        $x = $this->tokenRepository->search($criteria, $context)->getEntities()->first();
        $x;
    }
}
`
	const servicesPHP = `<?php
use App\Service\Importer;
use App\Webhook\TokenDeleted;
use function Symfony\Component\DependencyInjection\Loader\Configurator\service;
return static function ($container) {
    $services = $container->services();
    $services->set(Importer::class)
        ->args([service('swag_tag.repository')])
        ->arg('$second', service('product.repository'));
    $services->set(TokenDeleted::class)
        ->args([
            service('order.repository'),
            service('state_handler'),
            service('swag_tag.repository'),
        ])
        ->tag('webhook.handler');
};
`
	ca, idx, _ := shopwareShop(t, map[string]string{
		"custom/plugins/SwagExample/src/Service/Finder.php":   autowired,
		"src/Service/Importer.php":                            configured,
		"config/services.php":                                 servicesPHP,
		"custom/plugins/SwagExample/src/Command/TagCheck.php": documented,
		"src/Webhook/TokenDeleted.php":                        handler,
	})
	e := NewEngine(idx, ca)
	const product, example, tag = `?Shopware\Core\Content\Product\ProductEntity`, `?Swag\Example\Entity\ExampleEntity`, `?Swag\Example\Entity\TagEntity`
	repository := `Shopware\Core\Framework\DataAbstractionLayer\EntityRepository`
	for _, tt := range []struct {
		name, src string
		line      int
		want      string
	}{
		{"#[Autowire(service:)]", autowired, 17, product},
		{"#[Autowire('@id')]", autowired, 19, example},
		{"a @var with type arguments wins", autowired, 21, repository + `<Swag\Example\Entity\TagCollection>`},
		{"a declared type the repository isn't", autowired, 23, `Countable`},
		{"a service that isn't a repository", autowired, 25, repository},
		{"a @var without type arguments", autowired, 27, product},
		{"the constructor's @param", documented, 13, tag},
		{"services.php ->args() past a parent's arguments", handler, 15, tag},
		{"services.php ->args()", configured, 7, tag},
		{"services.php ->arg('$name')", configured, 9, product},
		{"services.xml by position", swagPlugin["custom/plugins/SwagExample/src/Service/Exporter.php"], 11, product},
		{"services.xml by key", swagPlugin["custom/plugins/SwagExample/src/Service/Exporter.php"], 13, tag},
	} {
		if got := typeAt(e, tt.src, tt.line); got != tt.want {
			t.Errorf("%s: $x = %q, want %q", tt.name, got, tt.want)
		}
	}
}

// Typing a property read on a repository a constructor gets, as every
// completion and hover after $this->products-> does.
func BenchmarkShopwareInjectedRepository(b *testing.B) {
	ca, idx, _ := shopwareShop(b, nil)
	e := NewEngine(idx, ca)
	src := swagPlugin["custom/plugins/SwagExample/src/Service/Exporter.php"]
	b.ReportAllocs()
	for b.Loop() {
		if got := typeAt(e, src, 11); got != `?Shopware\Core\Content\Product\ProductEntity` {
			b.Fatal(got)
		}
	}
}
