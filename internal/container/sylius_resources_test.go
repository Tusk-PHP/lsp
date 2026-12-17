package container

import (
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// syliusApp writes an app enabling a resource bundle whose Configuration.php
// declares defaults, whose app configuration in Resources/config overrides
// some, and whose config/packages overrides others.
func syliusApp(t *testing.T) (string, *symbols.Index) {
	t.Helper()
	root := t.TempDir()
	writeProjectFile(t, root, "config/bundles.php", `<?php
return [
    Shop\Bundle\ShopBundle::class => ['all' => true],
    Sylius\Bundle\ResourceBundle\SyliusResourceBundle::class => ['all' => true],
];
`)
	idx := symbols.NewIndex()
	index := func(rel, src string) {
		path := writeProjectFile(t, root, rel, src)
		idx.IndexFile(symbols.PathToURI(path), src)
	}
	index("vendor/shop/bundle/ShopBundle.php", "<?php\nnamespace Shop\\Bundle;\nclass ShopBundle {}\n")
	index("vendor/sylius/resource-bundle/SyliusResourceBundle.php", "<?php\nnamespace Sylius\\Bundle\\ResourceBundle;\nclass SyliusResourceBundle {}\n")
	writeProjectFile(t, root, "vendor/shop/bundle/DependencyInjection/Configuration.php", `<?php
namespace Shop\Bundle\DependencyInjection;
use Shop\Model\Book;
final class Configuration {
    public function getConfigTreeBuilder() {
        $treeBuilder = new TreeBuilder('shop_catalog');
        $treeBuilder->getRootNode()
            ->children()
                ->scalarNode('driver')->defaultValue('doctrine/orm')->end()
                ->arrayNode('resources')
                    ->children()
                        ->arrayNode('book')
                            ->children()
                                ->arrayNode('classes')
                                    ->children()
                                        ->scalarNode('model')->defaultValue(Book::class)->end()
                                        ->scalarNode('factory')->defaultValue('Shop\Factory\BookFactory')->end()
                                    ->end()
                                ->end()
                            ->end()
                        ->end()
                        ->arrayNode('author')
                            ->children()
                                ->arrayNode('classes')
                                    ->children()
                                        ->scalarNode('model')->defaultValue('Shop\Model\Author')->end()
                                        ->scalarNode('repository')->defaultValue('Shop\Repository\AuthorRepository')->end()
                                    ->end()
                                ->end()
                            ->end()
                        ->end()
                        ->arrayNode('shelf')
                            ->useAttributeAsKey('name')
                            ->arrayPrototype()
                                ->children()
                                    ->arrayNode('classes')
                                        ->children()
                                            ->scalarNode('repository')->defaultValue('Shop\Repository\ShelfRepository')->end()
                                        ->end()
                                    ->end()
                                ->end()
                            ->end()
                        ->end()
                    ->end()
                ->end()
            ->end();
        return $treeBuilder;
    }
}
`)
	writeProjectFile(t, root, "vendor/shop/bundle/DependencyInjection/ShopExtension.php", `<?php
final class ShopExtension { public function load(array $configs, $container) {
    $this->registerResources('shop', $config['driver'], $config['resources'], $container);
} }
`)
	// Sylius keeps its app configuration in a bundle's Resources/config.
	writeProjectFile(t, root, "vendor/shop/bundle/Resources/config/app/shop.yml", `shop_catalog:
    resources:
        book:
            classes:
                repository: Shop\Repository\BookRepository
        loan:
            classes:
                model: "%shop.model.book.class%"
        shelf:
            wall:
                classes:
                    model: Shop\Model\WallShelf
`)
	writeProjectFile(t, root, "config/packages/shop.yaml", `shop_catalog:
    resources:
        book:
            classes:
                model: App\Entity\Book
sylius_resource:
    resources:
        app.review:
            classes:
                model: App\Entity\Review
`)
	writeProjectFile(t, root, "config/packages/test/shop.yaml", "shop_catalog:\n    resources:\n        book:\n            classes:\n                model: App\\Test\\Book\n")
	// The app defines one of the ids itself.
	writeProjectFile(t, root, "config/services.yaml", "services:\n    shop.controller.author:\n        class: App\\Controller\\AuthorController\n")
	return root, idx
}

// ResourceBundle's ids are bound from the resource configuration: a class
// the app configures over the bundle's, the bundle's over its defaults, the
// defaults over ResourceBundle's own, each repository and factory typed with
// the resource's model.
func TestSyliusResourceIDs(t *testing.T) {
	root, idx := syliusApp(t)
	writeProjectFile(t, root, ".env", "APP_ENV=prod\n")
	ca := NewContainerAnalyzer(idx, root, "symfony")
	if err := ca.Analyze(); err != nil {
		t.Fatal(err)
	}
	type bound struct {
		concrete string
		args     []string
	}
	for id, want := range map[string]bound{
		"shop.repository.book":       {`Shop\Repository\BookRepository`, []string{`App\Entity\Book`}},
		"shop.factory.book":          {`Shop\Factory\BookFactory`, []string{`App\Entity\Book`}},
		"shop.manager.book":          {resourceORMManager, nil},
		"shop.controller.book":       {resourceDefaultController, nil},
		"shop.repository.author":     {`Shop\Repository\AuthorRepository`, []string{`Shop\Model\Author`}},
		"shop.factory.author":        {resourceDefaultFactory, []string{`Shop\Model\Author`}},
		"shop.controller.author":     {`App\Controller\AuthorController`, nil},
		"shop.repository.loan":       {resourceDefaultRepository, []string{`App\Entity\Book`}},
		"shop.repository.shelf_wall": {`Shop\Repository\ShelfRepository`, []string{`Shop\Model\WallShelf`}},
		"app.repository.review":      {resourceDefaultRepository, []string{`App\Entity\Review`}},
		"shop.repository.shelf_*":    {},
	} {
		b := ca.LookupBinding(id)
		var got bound
		if b != nil {
			got = bound{b.Concrete, b.TypeArgs}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %+v, want %+v", id, got, want)
		}
	}
	book := ca.LookupBinding("shop.repository.book")
	if want := symbols.PathToURI(filepath.Join(root, "config/packages/shop.yaml")); book.DefinitionURI != want || book.Definition.Start != (textpos.Position{Line: 2, Character: 8}) || book.Definition.End.Character != 12 {
		t.Errorf("shop.repository.book is defined at %s %+v, want config/packages/shop.yaml's book key", book.DefinitionURI, book.Definition)
	}
	if got := ca.LookupBinding("shop.repository.author").DefinitionURI; !strings.HasSuffix(got, "DependencyInjection/Configuration.php") {
		t.Errorf("shop.repository.author is defined in %s, want the bundle's Configuration.php", got)
	}

	// A resource configured only in test's packages uses it there.
	writeProjectFile(t, root, ".env", "APP_ENV=test\n")
	if err := ca.Analyze(); err != nil {
		t.Fatal(err)
	}
	if got := ca.LookupBinding("shop.repository.book").TypeArgs; !reflect.DeepEqual(got, []string{`App\Test\Book`}) {
		t.Errorf("book's model in test = %v", got)
	}
}

// A driver other than Doctrine ORM has no default repository or manager, a
// class given as an unknown parameter binds nothing, and the bindings
// follow a changed configuration file.
func TestSyliusResourceIDsBindOnlyWhatTheyKnow(t *testing.T) {
	root, idx := syliusApp(t)
	pkg := writeProjectFile(t, root, "config/packages/shop.yaml", `shop_catalog:
    driver: doctrine/mongodb-odm
    resources:
        book:
            classes:
                repository: "%app.book_repository.class%"
`)
	ca := NewContainerAnalyzer(idx, root, "symfony")
	if err := ca.Analyze(); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"shop.repository.book", "shop.manager.book", "shop.repository.loan", "app.repository.review"} {
		if b := ca.LookupBinding(id); b != nil {
			t.Errorf("%s bound to %s", id, b.Concrete)
		}
	}
	if got := concreteOf(ca, "shop.repository.author"); got != `Shop\Repository\AuthorRepository` {
		t.Errorf("a configured repository under another driver = %q", got)
	}
	writeProjectFile(t, root, "config/packages/shop.yaml", "shop_catalog:\n    resources:\n        book:\n            classes:\n                repository: App\\Repository\\Books\n")
	if err := ca.Update(pkg); err != nil {
		t.Fatal(err)
	}
	if got := concreteOf(ca, "shop.repository.book"); got != `App\Repository\Books` {
		t.Errorf("shop.repository.book after config/packages changed = %q", got)
	}
	if NewContainerAnalyzer(idx, root, "laravel").LookupBinding("shop.repository.book") != nil {
		t.Error("a Laravel project binds Sylius resources")
	}
}

// A repository fetched by id is typed with its model, so what it finds is.
func TestSyliusRepositoryFromTheContainerIsTyped(t *testing.T) {
	root, idx := syliusApp(t)
	// Aliases of a resource id keep its model.
	writeProjectFile(t, root, "config/services.yaml", "services:\n    shop.controller.author:\n        class: App\\Controller\\AuthorController\n    app.reviews:\n        alias: app.repository.review\n    app.reviews_short: '@app.repository.review'\n")
	idx.IndexFile("file:///Doctrine.php", "<?php\nnamespace Doctrine\\ORM;\n/** @template T of object */\nclass EntityRepository { /** @return ?T */ public function find($id) {} }\n")
	idx.IndexFile("file:///Sylius.php", "<?php\nnamespace Sylius\\Bundle\\ResourceBundle\\Doctrine\\ORM;\nclass EntityRepository extends \\Doctrine\\ORM\\EntityRepository {}\n")
	idx.IndexFile("file:///App.php", "<?php\nnamespace App\\Entity;\nclass Review {}\n")
	idx.IndexFile("file:///Container.php", "<?php\nnamespace Psr\\Container;\ninterface ContainerInterface { public function get(string $id); }\n")
	ca := NewContainerAnalyzer(idx, root, "symfony")
	if err := ca.Analyze(); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"app.reviews", "app.reviews_short"} {
		if b := ca.LookupBinding(id); b == nil || !slices.Equal(b.TypeArgs, []string{`App\Entity\Review`}) {
			t.Errorf("%s keeps the model: %+v", id, b)
		}
	}
	e := NewEngine(idx, ca)
	for _, id := range []string{"app.repository.review", "app.reviews", "app.reviews_short"} {
		src := "<?php\nfunction f(\\Psr\\Container\\ContainerInterface $c) {\n$review = $c->get('" + id + "')->find(1);\n$review;\n}\n"
		got := e.Resolver().ResolveVariableTypeTyped("$review", resolve.SplitLines(src), textpos.Position{Line: 3, Character: 1}, parser.ParseFile(src, token.Latest)).FullString()
		if got != `?App\Entity\Review` {
			t.Errorf("%s: $review = %q", id, got)
		}
	}
}

// A bundle's *Extension.php names its application: a change there rebinds
// the resources under the new name.
func TestSyliusResourceIDsFollowTheExtension(t *testing.T) {
	root, idx := syliusApp(t)
	ca := NewContainerAnalyzer(idx, root, "symfony")
	if err := ca.Analyze(); err != nil {
		t.Fatal(err)
	}
	ext := writeProjectFile(t, root, "vendor/shop/bundle/DependencyInjection/ShopExtension.php", `<?php
final class ShopExtension { public function load(array $configs, $container) {
    $this->registerResources('store', $config['driver'], $config['resources'], $container);
} }
`)
	if err := ca.Update(ext); err != nil {
		t.Fatal(err)
	}
	if ca.LookupBinding("store.repository.author") == nil || ca.LookupBinding("shop.repository.author") != nil {
		t.Errorf("the resources keep the old application name")
	}
}
