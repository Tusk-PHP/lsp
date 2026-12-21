package container

import "testing"

// Where the configuration doesn't say for sure which repository a property
// holds, the property keeps its declared type.
func TestShopwareInjectedRepositoryEdges(t *testing.T) {
	const services = `<?php
namespace App\Service;
use Shopware\Core\Framework\DataAbstractionLayer\EntityRepository;
use Symfony\Component\DependencyInjection\Attribute\Autowire;
class Attributes {
    public function __construct(
        #[Autowire(service: 'product.repository')] private EntityRepository|\Countable $union,
        #[\SensitiveParameter] private EntityRepository $otherAttribute,
        #[Autowire('%app.repository%')] private EntityRepository $parameter,
    ) {}
    public function run() {
        $x = $this->union;
        $x;
        $x = $this->otherAttribute;
        $x;
        $x = $this->parameter;
        $x;
    }
}
// Its repository is assigned in the constructor, not promoted.
class Assigned {
    private EntityRepository $repository;
    public function __construct(EntityRepository $products) { $this->repository = $products; }
    public function run() {
        $x = $this->repository;
        $x;
    }
}
// Two services of the class, given different repositories.
class Shared {
    public function __construct(private EntityRepository $repository) {}
    public function run() {
        $x = $this->repository->search($a, $b)->first();
        $x;
    }
}
// Two services of the class, given the same repository.
class Twice {
    public function __construct(private EntityRepository $repository) {}
    public function run() {
        $x = $this->repository->search($a, $b)->first();
        $x;
    }
}
// Two services of the class, one given more arguments.
class Longer {
    public function __construct(private EntityRepository $repository, private ?object $logger = null) {}
    public function run() {
        $x = $this->repository->search($a, $b)->first();
        $x;
    }
}
// Arguments the configuration gives in ways this doesn't follow.
class Unfollowed {
    public function __construct(
        private EntityRepository $fromVariable,
        private EntityRepository $byPosition,
        private EntityRepository $byBareName,
        private EntityRepository $fromList,
        private EntityRepository $afterUnpack,
    ) {}
    public function run() {
        $x = $this->byPosition->search($a, $b)->first();
        $x;
        $x = $this->byBareName;
        $x;
        $x = $this->fromList;
        $x;
        $x = $this->afterUnpack;
        $x;
    }
}
class Instanced {
    public function __construct(private EntityRepository $repository) {}
    public function run() {
        $x = $this->repository;
        $x;
    }
}
`
	const servicesPHP = `<?php
use App\Service;
use function Symfony\Component\DependencyInjection\Loader\Configurator\service;
return static function ($container) {
    $services = $container->services();
    $services->set(Service\Assigned::class)->args([service('product.repository')]);
    $services->set('shared.products', Service\Shared::class)->args([service('product.repository')]);
    $services->set('shared.tags', Service\Shared::class)->args([service('swag_tag.repository')]);
    $services->set('twice.a', Service\Twice::class)->args([service('product.repository')]);
    $services->set('twice.b', Service\Twice::class)->args([service('product.repository')]);
    $services->set('longer.a', Service\Longer::class)->args([service('product.repository')]);
    $services->set('longer.b', Service\Longer::class)->args([service('product.repository'), service('logger')]);
    $definition = $services->set(Service\Unfollowed::class);
    $definition->args([service('product.repository')]);
    $services->set(Service\Unfollowed::class)
        ->arg(1, service('product.repository'))
        ->arg('byBareName', service('product.repository'))
        ->args($list)
        ->args([...$common, 'x' => service('product.repository')]);
    $services->instanceof(Service\Instanced::class)->args([service('product.repository')]);
};
`
	ca, idx, _ := shopwareShop(t, map[string]string{
		"src/Service/Services.php": services,
		"config/services.php":      servicesPHP,
	})
	e := NewEngine(idx, ca)
	const product = `?Shopware\Core\Content\Product\ProductEntity`
	repository := `Shopware\Core\Framework\DataAbstractionLayer\EntityRepository`
	for _, tt := range []struct {
		name string
		line int
		want string
	}{
		{"a union declared type", 12, repository + `|Countable`},
		{"an attribute other than #[Autowire]", 14, repository},
		{"#[Autowire] of a parameter", 16, repository},
		{"a property the constructor assigns", 25, repository},
		{"services of one class given different repositories", 33, `?Shopware\Core\Framework\DataAbstractionLayer\Entity`},
		{"services of one class given the same repository", 41, product},
		{"services of one class given different arguments", 49, `?Shopware\Core\Framework\DataAbstractionLayer\Entity`},
		{"->arg() by position", 63, product},
		{"->arg() by a name without $", 65, repository},
		{"->args() of a variable", 67, repository},
		{"->args() past an unpacked list", 69, repository},
		{"_instanceof arguments", 76, repository},
	} {
		if got := typeAt(e, services, tt.line); got != tt.want {
			t.Errorf("%s: $x = %q, want %q", tt.name, got, tt.want)
		}
	}
	if b := ca.LookupBinding(`App\Service\Unfollowed`); b == nil || b.Arguments["1"] != "product.repository" || len(b.Arguments) != 1 {
		t.Errorf("Unfollowed is given %+v", b)
	}
}
