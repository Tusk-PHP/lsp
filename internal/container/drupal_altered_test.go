package container

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// What Drupal CMS showed: a service a service provider gives another class
// (the language module's language_manager), or a decorator replaces, isn't
// typed as its definition's class, while an interface alias to it is typed
// as the interface; and get() on what isn't the container (a typed data
// object's 'settings') isn't a service.
func TestDrupalAlteredServices(t *testing.T) {
	root, idx := drupalSite(t)
	web := func(rel, content string) { writeProjectFile(t, root, "web/"+rel, content) }
	web("core/core.services.yml", `services:
  language_manager:
    class: Drupal\Core\Language\LanguageManager
  Drupal\Core\Language\LanguageManagerInterface: '@language_manager'
  entity.repository:
    class: Drupal\Core\Entity\EntityRepository
  Drupal\Core\Entity\EntityRepositoryInterface: '@entity.repository'
  uuid:
    class: Drupal\Component\Uuid\Php
  settings:
    class: Drupal\Core\Site\Settings
  twig:
    class: Drupal\Core\Template\TwigEnvironment
`)
	web("core/lib/Drupal/Core/CoreServiceProvider.php", `<?php
namespace Drupal\Core;
class CoreServiceProvider {
    public function alter($container) {
        $uuid_service = $container->getDefinition('uuid');
        if (function_exists('uuid_create')) {
            $uuid_service->setClass('Drupal\Component\Uuid\Pecl');
        }
        $container->getDefinition('twig')->addArgument('x');
    }
}
`)
	web("core/modules/language/language.info.yml", "name: Language\ntype: module\nversion: VERSION\n")
	web("core/modules/language/src/LanguageServiceProvider.php", `<?php
namespace Drupal\language;
class LanguageServiceProvider {
    public function alter($container) {
        $definition = $container->getDefinition('language_manager');
        $definition->setClass('Drupal\language\ConfigurableLanguageManager')
            ->addArgument('config.factory');
    }
}
`)
	web("core/modules/workspaces/workspaces.info.yml", "name: Workspaces\ntype: module\nversion: VERSION\n")
	web("core/modules/workspaces/workspaces.services.yml", "services:\n  workspaces.entity.repository:\n    class: Drupal\\workspaces\\EntityRepository\n    decorates: entity.repository\n")
	idx.IndexFile("file:///Language.php", "<?php\nnamespace Drupal\\Core\\Language;\ninterface LanguageManagerInterface {}\nclass LanguageManager implements LanguageManagerInterface {}\n")
	idx.IndexFile("file:///EntityRepository.php", "<?php\nnamespace Drupal\\Core\\Entity;\ninterface EntityRepositoryInterface {}\nclass EntityRepository implements EntityRepositoryInterface {}\n")
	idx.IndexFile("file:///MyContainer.php", "<?php\nnamespace Drupal\\ckeditor5;\nclass MyContainer implements \\Symfony\\Component\\DependencyInjection\\ContainerInterface {}\nclass NotAContainer {}\n")
	idx.IndexFile("file:///Settings.php", "<?php\nnamespace Drupal\\Core\\Site;\nfinal class Settings {}\n")
	idx.IndexFile("file:///Twig.php", "<?php\nnamespace Drupal\\Core\\Template;\nclass TwigEnvironment {}\n")
	idx.IndexFile("file:///Context.php", "<?php\nnamespace Drupal\\ckeditor5;\nclass Context {\n    /** @return mixed */\n    public function getRoot() {}\n}\n")

	ca := NewContainerAnalyzer(idx, root, "drupal")
	if err := ca.Analyze(); err != nil {
		t.Fatal(err)
	}
	r := NewEngine(idx, ca).Resolver()
	for code, want := range map[string]string{
		`\Drupal::service('language_manager')`:                                    "",
		`\Drupal::service(\Drupal\Core\Language\LanguageManagerInterface::class)`: `Drupal\Core\Language\LanguageManagerInterface`,
		`\Drupal::service('entity.repository')`:                                   "",
		`\Drupal::service('Drupal\Core\Entity\EntityRepositoryInterface')`:        `Drupal\Core\Entity\EntityRepositoryInterface`,
		`\Drupal::service('workspaces.entity.repository')`:                        `Drupal\workspaces\EntityRepository`,
		`\Drupal::service('uuid')`:                                                "",
		`\Drupal::service('twig')`:                                                `Drupal\Core\Template\TwigEnvironment`,
		`\Drupal::service('settings')`:                                            `Drupal\Core\Site\Settings`,
		`(new Context())->getRoot()->get('settings')`:                             "",
		"function a(MyContainer $c) {\n    return $c->get('settings');\n}":        `Drupal\Core\Site\Settings`,
		"function b(NotAContainer $c) {\n    return $c->get('settings');\n}":      "",
		"function c(\\Unknown\\Thing $c) {\n    return $c->get('settings');\n}":   "",
		`$untyped->get('settings')`:                                               "",
		"function create(\\Symfony\\Component\\DependencyInjection\\ContainerInterface $container) {\n    return $container->get('settings');\n}": `Drupal\Core\Site\Settings`,
	} {
		t.Run(code, func(t *testing.T) {
			src := "<?php\nnamespace Drupal\\ckeditor5;\n" + code + ";\n"
			file := parser.ParseFile(src, token.Latest)
			var outer ast.Expr
			ast.Walk(file.Tree, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.MethodCall, *ast.StaticCall:
					if outer == nil || n.Bounds().End > outer.Bounds().End || n.Bounds().Start < outer.Bounds().Start {
						outer = n.(ast.Expr)
					}
				}
				return true
			})
			got := strings.TrimPrefix(r.NodeType(file, outer).FQN, `\`)
			if got == "mixed" {
				got = ""
			}
			if got != want {
				t.Errorf("type = %q, want %q", got, want)
			}
		})
	}
}
