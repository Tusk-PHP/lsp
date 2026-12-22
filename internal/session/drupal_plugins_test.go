package session

import (
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
)

const drupalPluginAPI = `<?php
namespace Drupal\Component\Plugin { interface PluginManagerInterface {
    public function createInstance($plugin_id, array $configuration = []);
} }
namespace Drupal\Component\Plugin\Attribute {
interface AttributeInterface {}
class Plugin implements AttributeInterface { public function __construct(string $id) {} } }
namespace Drupal\Core\Plugin { class DefaultPluginManager implements \Drupal\Component\Plugin\PluginManagerInterface {
    public function __construct($subdir, $namespaces, $module_handler, $plugin_interface = NULL, $attribute = NULL, $annotation = NULL) {}
} }
namespace Drupal\Core\Render\Attribute {
class RenderElement extends \Drupal\Component\Plugin\Attribute\Plugin {}
class FormElement extends RenderElement {} }
namespace Drupal\Core\Block\Attribute { class Block extends \Drupal\Component\Plugin\Attribute\Plugin {} }
namespace Drupal\views\Attribute { class ViewsJoin extends \Drupal\Component\Plugin\Attribute\Plugin {} }
`

const drupalManagers = `<?php
namespace Drupal\Core\Block;
use Drupal\Core\Block\Attribute\Block;
use Drupal\Core\Plugin\DefaultPluginManager;
class BlockManager extends DefaultPluginManager {
    public function __construct(\Traversable $namespaces, $module_handler) {
        parent::__construct('Plugin/Block', $namespaces, $module_handler, NULL, Block::class, 'Drupal\Core\Block\Annotation\Block');
    }
}
class ViewsManager extends DefaultPluginManager {
    public function __construct($type, \Traversable $namespaces, $module_handler) {
        parent::__construct("Plugin/views/$type", $namespaces, $module_handler);
    }
}
`

const drupalPluginPage = `<?php
namespace Drupal\shop\Controller;

class PageController {
    public function build(): array {
        \Drupal::service('plugin.manager.block')->createInstance('system_branding_block');
        \Drupal::service('plugin.manager.block')->createInstance('shop_cart');
        \Drupal::service('plugin.manager.views.join')->createInstance('standard');
        \Drupal::service('plugin.manager.views.filter')->createInstance('standard');
        return ['#type' => 'textfield'];
    }
}
`

var drupalPluginSite = map[string]string{
	"core/lib/Drupal.php":                          "<?php\nclass Drupal {\n    public static function service($id) {}\n}\n",
	"core/lib/Drupal/Component/Plugin/plugins.php": drupalPluginAPI,
	"core/lib/Drupal/Core/Block/BlockManager.php":  drupalManagers,
	"core/core.services.yml": `services:
  plugin.manager.block:
    class: Drupal\Core\Block\BlockManager
    arguments: ['@container.namespaces', '@module_handler']
  plugin.manager.views.join:
    class: Drupal\Core\Block\ViewsManager
    arguments: [join, '@container.namespaces']
  plugin.manager.views.filter:
    class: Drupal\Core\Block\ViewsManager
    arguments:
      - filter
      - '@container.namespaces'
`,
	"core/lib/Drupal/Core/Render/Element/Textfield.php":            "<?php\nnamespace Drupal\\Core\\Render\\Element;\nuse Drupal\\Core\\Render\\Attribute\\FormElement;\n#[FormElement('textfield')]\nclass Textfield {}\n",
	"core/modules/system/src/Plugin/Block/SystemBrandingBlock.php": "<?php\nnamespace Drupal\\system\\Plugin\\Block;\nuse Drupal\\Core\\Block\\Attribute\\Block;\n/** Shows the site's name. */\n#[Block(id: 'system_branding_block')]\nclass SystemBrandingBlock {}\n",
	"core/modules/views/src/Plugin/views/join/Standard.php":        "<?php\nnamespace Drupal\\views\\Plugin\\views\\join;\nuse Drupal\\views\\Attribute\\ViewsJoin;\n#[ViewsJoin('standard')]\nclass Standard {}\n",
	"core/modules/views/src/Plugin/views/filter/Standard.php":      "<?php\nnamespace Drupal\\views\\Plugin\\views\\filter;\nuse Drupal\\Component\\Plugin\\Attribute\\Plugin;\n#[Plugin('standard')]\nclass Standard {}\n",
	"modules/custom/shop/src/Plugin/Block/CartBlock.php":           "<?php\nnamespace Drupal\\shop\\Plugin\\Block;\n/**\n * Shows the cart.\n *\n * @Block(\n *   id = \"shop_cart\",\n * )\n */\nclass CartBlock {}\n",
	"modules/custom/shop/src/Controller/PageController.php":        drupalPluginPage,
}

// Go to definition and hover on a plugin's id reach its class: through the
// manager a service id names, by the type the service is built for, through
// an annotation, and from a render array's '#type'.
func TestDrupalPluginIDs(t *testing.T) {
	s, root := openProject(t, drupalPluginSite)
	const file = "modules/custom/shop/src/Controller/PageController.php"
	uri := siteURI(root, file)
	for _, c := range []struct{ anchor, want, hover string }{
		{"block')->createInstance('system", "core/modules/system/src/Plugin/Block/SystemBrandingBlock.php:5", "Shows the site's name."},
		{"block')->createInstance('shop", "modules/custom/shop/src/Plugin/Block/CartBlock.php:9", "Shows the cart."},
		{"join')->createInstance('stand", "core/modules/views/src/Plugin/views/join/Standard.php:4", "Standard"},
		{"filter')->createInstance('stand", "core/modules/views/src/Plugin/views/filter/Standard.php:4", "Standard"},
		{"'#type' => 'text", "core/lib/Drupal/Core/Render/Element/Textfield.php:4", "Textfield"},
	} {
		pos := positionOf(t, drupalPluginPage, c.anchor, len(c.anchor))
		loc := s.Analyzer().FindDefinition(uri, drupalPluginPage, pos)
		if loc == nil {
			t.Errorf("%s: no definition", c.anchor)
		} else if got := locationNames(t, root, []protocol.Location{*loc}); got[0] != c.want {
			t.Errorf("%s: definition = %s, want %s", c.anchor, got[0], c.want)
		}
		if h := s.Hover().GetHover(uri, drupalPluginPage, pos); h == nil || !strings.Contains(h.Contents.Value, c.hover) {
			t.Errorf("%s: hover = %v, want %q", c.anchor, h, c.hover)
		}
	}
}

func TestDrupalPluginIDCompletion(t *testing.T) {
	s, root := openProject(t, drupalPluginSite)
	uri := siteURI(root, "modules/custom/shop/src/Controller/PageController.php")
	for anchor, want := range map[string][]string{
		"block')->createInstance('": {"shop_cart", "system_branding_block"},
		"'#type' => '":              {"textfield"},
	} {
		var labels []string
		for _, item := range s.Completion().GetCompletions(uri, drupalPluginPage, positionOf(t, drupalPluginPage, anchor, len(anchor))) {
			labels = append(labels, item.Label)
		}
		if !slices.Equal(labels, want) {
			t.Errorf("%s: completions = %v, want %v", anchor, labels, want)
		}
	}
}
