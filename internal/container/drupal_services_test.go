package container

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// drupalSite writes a Drupal site in web/: core's services, a core module, a
// core test module, a contrib and a custom module with a hook class, and a
// services file no extension owns. It indexes the classes the services name.
func drupalSite(t *testing.T) (string, *symbols.Index) {
	t.Helper()
	root := t.TempDir()
	web := func(rel, content string) string { return writeProjectFile(t, root, "web/"+rel, content) }
	writeProjectFile(t, root, "composer.json", `{"require": {"drupal/core-recommended": "^11"}}`)
	web("core/lib/Drupal.php", "<?php\nclass Drupal {\n    public static function service($id) {}\n}\n")
	web("core/core.services.yml", `parameters:
  session.storage.options: {}
services:
  _defaults:
    autoconfigure: true
  entity_type.manager:
    class: Drupal\Core\Entity\EntityTypeManager
    arguments: ['@container.namespaces', '@module_handler']
  Drupal\Core\Entity\EntityTypeManagerInterface: '@entity_type.manager'
  logger.channel_base:
    abstract: true
    class: Drupal\Core\Logger\LoggerChannel
    factory: ['@logger.factory', 'get']
  logger.channel.default:
    parent: logger.channel_base
    arguments: ['system']
  logger.channel.php:
    parent: logger.channel.default
  current_user:
    class: Drupal\Core\Session\AccountProxy
  Drupal\Core\Session\AccountInterface:
    alias: current_user
  Drupal\Core\Datetime\DateFormatter: ~
`)
	web("core/modules/node/node.info.yml", "name: Node\ntype: module\nversion: VERSION\n")
	web("core/modules/node/node.services.yml", "services:\n  node.grant_storage:\n    class: Drupal\\node\\NodeGrantDatabaseStorage\n")
	web("core/modules/system/tests/modules/test_mod/test_mod.info.yml", "name: Test\ntype: module\nversion: VERSION\n")
	web("core/modules/system/tests/modules/test_mod/test_mod.services.yml", "services:\n  test_mod.thing:\n    class: Drupal\\test_mod\\Thing\n")
	web("modules/contrib/token/token.info.yml", "name: Token\ntype: module\ncore_version_requirement: ^10 || ^11\n")
	web("modules/contrib/token/token.services.yml", "services:\n  token.entity_mapper:\n    class: Drupal\\token\\TokenEntityMapper\n")
	web("modules/custom/greeting/greeting.info.yml", "name: Greeting\ntype: module\ncore_version_requirement: ^11\n")
	web("modules/custom/greeting/greeting.services.yml", "services:\n  _defaults:\n    autowire: true\n  greeting.greeter:\n    class: Drupal\\greeting\\Greeter\n")
	web("modules/custom/greeting/src/Hook/GreetingHooks.php", "<?php\nnamespace Drupal\\greeting\\Hook;\nclass GreetingHooks {}\n")
	web("modules/custom/greeting/src/Greeter.php", "<?php\nnamespace Drupal\\greeting;\nclass Greeter {}\n")
	web("modules/custom/stray.services.yml", "services:\n  stray.service:\n    class: Stray\n")

	idx := symbols.NewIndex()
	for uri, src := range map[string]string{
		"file:///Drupal.php":            "<?php\nclass Drupal {\n    /** @return mixed */\n    public static function service($id) {}\n}\n",
		"file:///EntityTypeManager.php": "<?php\nnamespace Drupal\\Core\\Entity;\ninterface EntityTypeManagerInterface {}\nclass EntityTypeManager implements EntityTypeManagerInterface {\n    public function getStorage(string $entity_type_id): EntityStorageInterface {}\n}\ninterface EntityStorageInterface {}\n",
		"file:///AccountProxy.php":      "<?php\nnamespace Drupal\\Core\\Session;\ninterface AccountInterface {}\nclass AccountProxy implements AccountInterface {}\n",
		"file:///LoggerChannel.php":     "<?php\nnamespace Drupal\\Core\\Logger;\nclass LoggerChannel {}\n",
		"file:///DateFormatter.php":     "<?php\nnamespace Drupal\\Core\\Datetime;\nclass DateFormatter {}\n",
		"file:///Greeter.php":           "<?php\nnamespace Drupal\\greeting;\nclass Greeter {}\n",
		"file:///Container.php":         "<?php\nnamespace Symfony\\Component\\DependencyInjection;\ninterface ContainerInterface {\n    public function get(string $id): ?object;\n}\n",
	} {
		idx.IndexFile(uri, src)
	}
	return root, idx
}

// Every extension's services file is read with core's, with aliases,
// parents, class-less services and hook classes; test modules and a file no
// extension owns aren't.
func TestDrupalServices(t *testing.T) {
	root, idx := drupalSite(t)
	ca := NewContainerAnalyzer(idx, root, "drupal")
	if err := ca.Analyze(); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{
		"entity_type.manager":                           `Drupal\Core\Entity\EntityTypeManager`,
		`Drupal\Core\Entity\EntityTypeManagerInterface`: `Drupal\Core\Entity\EntityTypeManager`,
		"logger.channel.default":                        `Drupal\Core\Logger\LoggerChannel`,
		"logger.channel.php":                            `Drupal\Core\Logger\LoggerChannel`,
		`Drupal\Core\Session\AccountInterface`:          `Drupal\Core\Session\AccountProxy`,
		`Drupal\Core\Datetime\DateFormatter`:            `Drupal\Core\Datetime\DateFormatter`,
		"node.grant_storage":                            `Drupal\node\NodeGrantDatabaseStorage`,
		"token.entity_mapper":                           `Drupal\token\TokenEntityMapper`,
		"greeting.greeter":                              `Drupal\greeting\Greeter`,
		`Drupal\greeting\Hook\GreetingHooks`:            `Drupal\greeting\Hook\GreetingHooks`,
		"_defaults":                                     "",
		"test_mod.thing":                                "",
		"stray.service":                                 "",
	} {
		if got := concreteOf(ca, id); got != want {
			t.Errorf("%s = %q, want %q", id, got, want)
		}
	}

	greeter := ca.LookupBinding("greeting.greeter")
	services := filepath.Join(root, "web/modules/custom/greeting/greeting.services.yml")
	if want := symbols.PathToURI(services); greeter.DefinitionURI != want || greeter.Definition.Start.Line != 3 {
		t.Errorf("greeting.greeter is defined at %s line %d, want %s line 3", greeter.DefinitionURI, greeter.Definition.Start.Line, want)
	}
	if got := ca.WatchGlobs(); !reflect.DeepEqual(got, []string{"**/*.services.yml"}) {
		t.Errorf("watch globs = %v", got)
	}

	// A changed services file is read again, and a deleted one dropped.
	writeProjectFile(t, root, "web/modules/custom/greeting/greeting.services.yml", "services:\n  greeting.greeter:\n    class: Drupal\\greeting\\LoudGreeter\n")
	if err := ca.Update(services); err != nil {
		t.Fatal(err)
	}
	if got := concreteOf(ca, "greeting.greeter"); got != `Drupal\greeting\LoudGreeter` {
		t.Errorf("greeting.greeter after the change = %q", got)
	}
	if err := os.RemoveAll(filepath.Join(root, "web/modules/custom/greeting")); err != nil {
		t.Fatal(err)
	}
	if err := ca.Update(services, filepath.Join(root, "web/modules/custom/greeting/src/Hook/GreetingHooks.php")); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"greeting.greeter", `Drupal\greeting\Hook\GreetingHooks`} {
		if got := concreteOf(ca, id); got != "" {
			t.Errorf("%s = %q after its module was removed", id, got)
		}
	}
}

// \Drupal::service() and a create() factory's $container->get() are typed
// from the services files, and members chain on.
func TestDrupalServiceCallType(t *testing.T) {
	root, idx := drupalSite(t)
	ca := NewContainerAnalyzer(idx, root, "drupal")
	if err := ca.Analyze(); err != nil {
		t.Fatal(err)
	}
	r := NewEngine(idx, ca).Resolver()
	for code, want := range map[string]string{
		`\Drupal::service('entity_type.manager')`:                           `Drupal\Core\Entity\EntityTypeManager`,
		`\Drupal::service('entity_type.manager')->getStorage('node')`:       `Drupal\Core\Entity\EntityStorageInterface`,
		`\Drupal::service('Drupal\Core\Entity\EntityTypeManagerInterface')`: `Drupal\Core\Entity\EntityTypeManager`,
		`\Drupal::service(\Drupal\Core\Session\AccountInterface::class)`:    `Drupal\Core\Session\AccountProxy`,
		`\Drupal::service('greeting.greeter')`:                              `Drupal\greeting\Greeter`,
		"function create(\\Symfony\\Component\\DependencyInjection\\ContainerInterface $container) {\n    return $container->get('current_user');\n}": `Drupal\Core\Session\AccountProxy`,
		`\Drupal::service('unknown.service')`:    "mixed", // its declared return type
		`\Other::service('entity_type.manager')`: "",
		// get() on what isn't known to be the container, such as an entity's
		// field or a typed data object, isn't a service.
		`$untyped->get('current_user')`: "",
	} {
		t.Run(code, func(t *testing.T) {
			src := "<?php\nnamespace Drupal\\greeting;\n" + code + ";\n"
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
			if outer == nil {
				t.Fatal("no call")
			}
			if got := r.NodeType(file, outer).FQN; strings.TrimPrefix(got, `\`) != want {
				t.Errorf("type = %q, want %q", got, want)
			}
		})
	}
}
