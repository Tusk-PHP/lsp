package completion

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

// Plugin ids complete with those of the type the manager or '#type' takes,
// and with every plugin's when the manager's type isn't known.
func TestDrupalPluginCompletion(t *testing.T) {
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
	complete := func(text string) []protocol.CompletionItem {
		return p.GetCompletions(drupalPluginUsesURI, drupalPluginUses, afterText(t, drupalPluginUses, text))
	}
	labels := func(items []protocol.CompletionItem) string {
		var out []string
		for _, item := range items {
			out = append(out, item.Label)
		}
		return strings.Join(out, " ")
	}
	if got := labels(complete("$blocks->createInstance('")); strings.Contains(got, "legacy") {
		t.Errorf("without Drupal plugins, offered %q", got)
	}
	p.SetDrupalPlugins(frameworkdrupal.DiscoverPlugins(idx))
	for text, want := range map[string]string{
		"$blocks->createInstance('":        "legacy system_branding_block",
		"$blocks->createInstance('system_": "system_branding_block",
		"$blocks->createInstance('m":       "",
		"'#type' => '":                     "textfield",
		// The annotation's class isn't indexed, so only a manager that
		// names it tells that it's a plugin's.
		"$any->createInstance('": "system_branding_block textfield",
	} {
		if got := labels(complete(text)); got != want {
			t.Errorf("%s: offered %q, want %q", text, got, want)
		}
	}
	items := complete("$blocks->createInstance('system_")
	if len(items) != 1 || items[0].Detail != `Drupal\system\Plugin\Block\SystemBrandingBlock` || items[0].Documentation != "Shows the site's name." {
		t.Fatalf("item = %+v", items)
	}
	end := afterText(t, drupalPluginUses, "$blocks->createInstance('system_")
	start := protocol.Position{Line: end.Line, Character: end.Character - len("system_")}
	if edit := items[0].TextEdit; edit == nil || edit.NewText != "system_branding_block" || edit.Range != (protocol.Range{Start: start, End: end}) {
		t.Errorf("edit = %+v, want the typed part replaced", edit)
	}
	if got := labels(complete("strlen('leg")); strings.Contains(got, "legacy") {
		t.Errorf("strlen() offered %q", got)
	}
}
