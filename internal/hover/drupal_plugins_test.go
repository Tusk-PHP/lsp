package hover

import (
	"strings"
	"testing"

	frameworkdrupal "github.com/Tusk-PHP/lsp/internal/framework/drupal"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const drupalPluginCore = `<?php
namespace Drupal\Component\Plugin { interface PluginManagerInterface {
    public function createInstance($plugin_id, array $configuration = []);
    public function getDefinition($plugin_id, $exception_on_invalid = TRUE);
} }
namespace Drupal\Component\Plugin\Attribute {
interface AttributeInterface {}
class Plugin implements AttributeInterface { public function __construct(string $id) {} } }
namespace Drupal\Core\Plugin { class DefaultPluginManager implements \Drupal\Component\Plugin\PluginManagerInterface {
    public function __construct($subdir, $namespaces, $module_handler, $plugin_interface = NULL, $attribute = NULL, $annotation = NULL) {}
} }
namespace Drupal\Core\Render\Attribute { class RenderElement extends \Drupal\Component\Plugin\Attribute\Plugin {} }
namespace Drupal\Core\Block\Attribute { class Block extends \Drupal\Component\Plugin\Attribute\Plugin {} }
namespace Drupal\Core\Block { class BlockManager extends \Drupal\Core\Plugin\DefaultPluginManager {
    public function __construct($namespaces, $module_handler) {
        parent::__construct('Plugin/Block', $namespaces, $module_handler, NULL, \Drupal\Core\Block\Attribute\Block::class, 'Drupal\Core\Block\Annotation\Block');
    }
} }
`

const drupalPluginBranding = `<?php
namespace Drupal\system\Plugin\Block;
use Drupal\Core\Block\Attribute\Block;
/**
 * Shows the site's name.
 */
#[Block(id: 'system_branding_block')]
class SystemBrandingBlock {}
`

const drupalPluginLegacy = `<?php
namespace Drupal\old\Plugin\Block;
/**
 * Lists old things.
 *
 * @Block(id = "legacy")
 */
class LegacyBlock {}
`

const drupalPluginTextfield = `<?php
namespace Drupal\Core\Render\Element;
use Drupal\Core\Render\Attribute\RenderElement;
/**
 * A one-line text field.
 */
#[RenderElement('textfield')]
class Textfield {}
`

const drupalPluginUses = `<?php
namespace Drupal\shop;
use Drupal\Core\Block\BlockManager;
use Drupal\Component\Plugin\PluginManagerInterface;
class Page {
    public function build(BlockManager $blocks, PluginManagerInterface $any): array {
        $blocks->createInstance('system_branding_block');
        $blocks->getDefinition('legacy');
        $blocks->createInstance('missing');
        $any->createInstance('system_branding_block');
        strlen('legacy_not');
        return ['#type' => 'textfield', '#title' => 'textfield_not'];
    }
}
`

const drupalPluginUsesURI = "file:///site/modules/shop/src/Page.php"

// afterText is the position after text in the source.
func afterText(t *testing.T, src, text string) protocol.Position {
	t.Helper()
	i := strings.Index(src, text)
	if i < 0 {
		t.Fatalf("%q isn't in the source", text)
	}
	i += len(text)
	return protocol.Position{Line: strings.Count(src[:i], "\n"), Character: i - strings.LastIndex(src[:i], "\n") - 1}
}

// Hovering a plugin's id shows its class.
func TestDrupalPluginHover(t *testing.T) {
	idx := symbols.NewIndex()
	for uri, src := range map[string]string{
		"file:///site/core/stubs.php": drupalPluginCore,
		"file:///site/core/modules/system/src/Plugin/Block/SystemBrandingBlock.php": drupalPluginBranding,
		"file:///site/modules/old/src/Plugin/Block/LegacyBlock.php":                 drupalPluginLegacy,
		"file:///site/core/lib/Drupal/Core/Render/Element/Textfield.php":            drupalPluginTextfield,
		drupalPluginUsesURI: drupalPluginUses,
	} {
		idx.IndexFile(uri, src)
	}
	p := NewProvider(idx, nil, "drupal")
	const id = "createInstance('system_bra"
	if h := p.GetHover(drupalPluginUsesURI, drupalPluginUses, afterText(t, drupalPluginUses, id)); h != nil {
		t.Errorf("without Drupal plugins, hover = %+v", h)
	}
	p.SetDrupalPlugins(frameworkdrupal.DiscoverPlugins(idx))
	for text, want := range map[string][]string{
		id:                     {"SystemBrandingBlock", "Shows the site's name."},
		"getDefinition('leg":   {"LegacyBlock", "Lists old things."},
		"'#type' => 'text":     {"Textfield", "A one-line text field."},
		"createInstance('miss": nil, "$any->createInstance('system": nil, "strlen('leg": nil, "'#title' => 'text": nil,
	} {
		h := p.GetHover(drupalPluginUsesURI, drupalPluginUses, afterText(t, drupalPluginUses, text))
		if want == nil && h != nil {
			t.Errorf("%s: hover = %+v, want none", text, h)
		}
		for _, part := range want {
			if h == nil || !strings.Contains(h.Contents.Value, part) {
				t.Errorf("%s: hover = %+v, want %q in it", text, h, part)
			}
		}
	}
	idx.RemoveFile("file:///site/core/modules/system/src/Plugin/Block/SystemBrandingBlock.php")
	if h := p.GetHover(drupalPluginUsesURI, drupalPluginUses, afterText(t, drupalPluginUses, id)); h != nil {
		t.Errorf("once its class is gone, hover = %+v", h)
	}
}
