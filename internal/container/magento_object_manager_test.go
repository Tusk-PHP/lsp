package container

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// Magento's object manager gives an object of the class it's asked for, with
// get() and create(); create() on anything else is that class's own method.
func TestMagentoObjectManagerGivesTheClassItsAskedFor(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///om.php", `<?php
namespace Magento\Framework;
interface ObjectManagerInterface { public function create($type, array $arguments = []); public function get($type); }
class Forms { public function create($type) {} public function get($type) {} }
namespace Magento\Framework\App;
class ObjectManager implements \Magento\Framework\ObjectManagerInterface { public static function getInstance(): static {} public function create($type, array $arguments = []) {} public function get($type) {} }
namespace App;
interface StoreInterface {}
class Order {}
`)
	r := NewEngine(idx, NewContainerAnalyzer(idx, t.TempDir(), "magento")).Resolver()
	const om = "/** @var \\Magento\\Framework\\ObjectManagerInterface $om */\n$om = om();\n"
	for code, want := range map[string]string{
		om + `$om->get(\App\StoreInterface::class);`:                                                      `App\StoreInterface`,
		om + `$om->create(\App\Order::class, ['data' => []]);`:                                            `App\Order`,
		om + `$om->create('App\Order');`:                                                                  `App\Order`,
		"$i = \\Magento\\Framework\\App\\ObjectManager::getInstance();\n$i->get(\\App\\Order::class);":    `App\Order`,
		"$i = \\Magento\\Framework\\App\\ObjectManager::getInstance();\n$i->create(\\App\\Order::class);": `App\Order`,
		om + `$om->create($type);`:                                                                        "",
		om + `$om->create();`:                                                                             "",
		`(new \Magento\Framework\Forms())->create(\App\Order::class);`:                                    "",
		`(new \Magento\Framework\Forms())->get(\App\Order::class);`:                                       "",
		`$unknown->create(\App\Order::class);`:                                                            "",
	} {
		src := "<?php\n" + code
		file, call := lastCall(t, src)
		if got := resolve.PlainTypeName(r.NodeType(file, call)); got != want {
			t.Errorf("%s is %q, want %q", code, got, want)
		}
	}
}
