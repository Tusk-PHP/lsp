package symfony

import (
	"reflect"
	"testing"

	phpparser "github.com/Tusk-PHP/lsp/internal/php/parser"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

const shopConfiguration = `<?php
namespace Shop\Bundle\DependencyInjection;

use Shop\Model\Book;
use Shop\Model as M;
use Sylius\Bundle\ResourceBundle\SyliusResourceBundle;

final class Configuration
{
    public function getConfigTreeBuilder()
    {
        $treeBuilder = new TreeBuilder('shop_catalog');
        $rootNode = $treeBuilder->getRootNode();
        $rootNode
            ->children()
                ->arrayNode('settings')
                    ->useAttributeAsKey('name')
                    ->variablePrototype()->end()
                ->end()
                ->scalarNode('driver')->defaultValue(SyliusResourceBundle::DRIVER_DOCTRINE_ORM)->end()
            ->end();
        $this->addResourcesSection($rootNode);
        return $treeBuilder;
    }

    private function addResourcesSection($node): void
    {
        $node
            ->children()
                ->arrayNode('resources')
                    ->addDefaultsIfNotSet()
                    ->children()
                        ->arrayNode('book')
                            ->children()
                                ->arrayNode('classes')
                                    ->children()
                                        ->scalarNode('model')->defaultValue(Book::class)->end()
                                        ->scalarNode('repository')->cannotBeEmpty()->end()
                                        ->scalarNode('factory')->defaultValue('Shop\Factory\BookFactory')->end()
                                    ->end()
                                ->end()
                                ->arrayNode('translation')
                                    ->children()
                                        ->arrayNode('classes')
                                            ->children()
                                                ->scalarNode('model')->defaultValue(M\BookTranslation::class)->end()
                                            ->end()
                                        ->end()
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
                                            ->scalarNode('repository')->defaultValue(\Shop\Repository\ShelfRepository::class)->end()
                                            ->scalarNode('model')->defaultValue(static::class)->end()
                                        ->end()
                                    ->end()
                                ->end()
                            ->end()
                        ->end()
                    ->end()
                ->end()
            ->end();
    }
}
`

const shopExtension = `<?php
final class ShopCatalogExtension extends AbstractResourceExtension
{
    public function load(array $configs, $container): void
    {
        $config = $this->processConfiguration($this->getConfiguration([], $container), $configs);
        $this->registerResources('shop', $config['driver'], $config['resources'], $container);
    }
}
`

// A bundle's Configuration.php gives its configuration key, its driver and
// each resource's default classes, a translation's and a prototype's too;
// its extension gives the application name.
func TestParseResourceBundle(t *testing.T) {
	b, ok := ParseResourceBundle(shopConfiguration, shopExtension, phpparser.AnyGrammar())
	if !ok {
		t.Fatal("not a resource bundle")
	}
	if b.Alias != "shop_catalog" || b.Application != "shop" || b.Driver != DriverDoctrineORM {
		t.Errorf("bundle = %q %q %q", b.Alias, b.Application, b.Driver)
	}
	want := []Resource{
		{Name: "book", Path: []string{"book"}, Key: "book", Classes: map[string]string{"model": `Shop\Model\Book`, "factory": `Shop\Factory\BookFactory`}, At: textpos.Position{Line: 32, Character: 37}},
		{Name: "book_translation", Path: []string{"book", "translation"}, Key: "translation", Classes: map[string]string{"model": `Shop\Model\BookTranslation`}, At: textpos.Position{Line: 41, Character: 45}},
		{Name: "shelf_*", Path: []string{"shelf", "*"}, Key: "*", Classes: map[string]string{"repository": `Shop\Repository\ShelfRepository`}, At: textpos.Position{Line: 54, Character: 30}},
	}
	if !reflect.DeepEqual(b.Defaults, want) {
		t.Errorf("defaults =\n%+v\nwant\n%+v", b.Defaults, want)
	}

	// A literal driver in registerResources() wins over the configuration's.
	ext := `<?php $this->registerResources('shop', 'doctrine/mongodb-odm', $config['resources'], $container);`
	if b, _ := ParseResourceBundle(shopConfiguration, ext, phpparser.AnyGrammar()); b.Driver != "doctrine/mongodb-odm" {
		t.Errorf("driver = %q", b.Driver)
	}
	for name, ext := range map[string]string{
		"no registration":          `<?php class X { function load() {} }`,
		"an application not named": `<?php $this->registerResources($app, 'doctrine/orm', $config['resources'], $c);`,
	} {
		if _, ok := ParseResourceBundle(shopConfiguration, ext, phpparser.AnyGrammar()); ok {
			t.Errorf("%s: read as a resource bundle", name)
		}
	}
	if _, ok := ParseResourceBundle(`<?php $node->children();`, shopExtension, phpparser.AnyGrammar()); ok {
		t.Error("a configuration with no tree builder was read")
	}
}

// YAML configures resources by bundle key, nested ones joined, in when@
// blocks and in one-line flow mappings; the rest of the file is skipped.
func TestParseResourceYAML(t *testing.T) {
	src := `# Shop
imports:
    - { resource: "other.yaml" }
shop_catalog:
    driver: doctrine/orm # the default
    settings:
        note: |
            resources: not here
            classes: none
    resources:
        book:
            classes:
                model: App\Entity\Book
                repository: "App\\Repository\\BookRepository"
            translation:
                classes: { model: App\Entity\BookTranslation, factory: 'App\Factory\T' }
        product:
            attribute:
                classes:
                    model: '%shop.model.book.class%'
        list:
            - classes: ignored
shop_empty:
    resources: ~
when@test:
    shop_catalog:
        resources:
            book:
                classes:
                    model: App\Test\Book
`
	got := ParseResourceYAML(src)
	want := []ResourceConfig{
		{Alias: "shop_catalog", Driver: "doctrine/orm", Resources: []Resource{
			{Name: "book", Path: []string{"book"}, Key: "book", Classes: map[string]string{"model": `App\Entity\Book`, "repository": `App\Repository\BookRepository`}, At: textpos.Position{Line: 10, Character: 8}},
			{Name: "book_translation", Path: []string{"book", "translation"}, Key: "translation", Classes: map[string]string{"model": `App\Entity\BookTranslation`, "factory": `App\Factory\T`}, At: textpos.Position{Line: 14, Character: 12}},
			{Name: "product_attribute", Path: []string{"product", "attribute"}, Key: "attribute", Classes: map[string]string{"model": "%shop.model.book.class%"}, At: textpos.Position{Line: 17, Character: 12}},
		}},
		{Alias: "shop_catalog", Env: "test", Resources: []Resource{
			{Name: "book", Path: []string{"book"}, Key: "book", Classes: map[string]string{"model": `App\Test\Book`}, At: textpos.Position{Line: 27, Character: 12}},
		}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("configs =\n%+v\nwant\n%+v", got, want)
	}
	if got := ParseResourceYAML("framework:\n    secret: x\n"); len(got) != 0 {
		t.Errorf("a file with no resources = %+v", got)
	}
}
