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
        /** @var EntityRepository */
        #[Autowire(service: 'product.repository')] private EntityRepository $documented,
        #[Autowire(service: 'product.repository')] private \Countable $unrelated,
        #[Autowire(service: 'logger')] private EntityRepository $notARepository,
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
	const servicesPHP = `<?php
use App\Service\Importer;
use function Symfony\Component\DependencyInjection\Loader\Configurator\service;
return static function ($container) {
    $services = $container->services();
    $services->set(Importer::class)
        ->args([service('swag_tag.repository')])
        ->arg('$second', service('product.repository'));
};
`
	ca, idx, _ := shopwareShop(t, map[string]string{
		"custom/plugins/SwagExample/src/Service/Finder.php": autowired,
		"src/Service/Importer.php":                          configured,
		"config/services.php":                               servicesPHP,
	})
	e := NewEngine(idx, ca)
	const product, example, tag = `?Shopware\Core\Content\Product\ProductEntity`, `?Swag\Example\Entity\ExampleEntity`, `?Swag\Example\Entity\TagEntity`
	repository := `Shopware\Core\Framework\DataAbstractionLayer\EntityRepository`
	for _, tt := range []struct {
		name, src string
		line      int
		want      string
	}{
		{"#[Autowire(service:)]", autowired, 15, product},
		{"#[Autowire('@id')]", autowired, 17, example},
		{"a @var on the property wins", autowired, 19, repository},
		{"a declared type the repository isn't", autowired, 21, `Countable`},
		{"a service that isn't a repository", autowired, 23, repository},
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
