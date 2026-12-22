package drupal

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/resolve"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/ast"
)

const pluginUses = `<?php
namespace Drupal\old;
use Drupal\Core\Block\BlockManager;
use Drupal\Core\Block\LinkManager;
use Drupal\Component\Plugin\PluginManagerInterface;
use Drupal\views\Plugin\ViewsHandlerManager;
class Uses {
    public function run(BlockManager $blocks, LinkManager $links, PluginManagerInterface $any, ViewsHandlerManager $views, $untyped, bool $many) {
        $blocks->createInstance('create', ['id' => 'config']);
        $blocks->getDefinition("define", FALSE);
        $blocks->hasDefinition(plugin_id: 'named');
        $blocks->createInstance(configuration: 'other_name');
        $blocks->getDefinition('def', 'second');
        $blocks->clear('other_method');
        $blocks->createInstance($variable);
        $links->createInstance('link');
        $any->createInstance('any');
        $views->createInstance('view');
        $untyped->createInstance('untyped');
        BlockManager::createInstance('static');
        createInstance('function');
        $form = [
            '#type' => 'element',
            '#title' => 'title',
            'child' => ["#type" => "inner", '#value' => f(['#type' => 'argument'])],
            'either' => ['#type' => $many ? 'checkboxes' : 'radios'],
            'call' => ['#type' => type('nested')],
            'type' => 'plain_type',
            '#type' => $dynamic,
        ];
        $form['x']['#type'] = 'assigned';
        $form['x']['#title'] = 'assigned_title';
        $form['x']['#type'] .= 'appended';
        $type = 'variable';
    }
}
`

func TestPluginNameAt(t *testing.T) {
	idx, _ := indexTree(t, pluginSite)
	plugins := DiscoverPlugins(idx)
	const uri = "file:///Uses.php"
	idx.IndexFile(uri, pluginUses)
	r := resolve.NewResolver(idx)
	at := func(text string, plugins *Plugins) (PluginName, bool) {
		i := strings.Index(pluginUses, "'"+text)
		if i < 0 {
			i = strings.Index(pluginUses, `"`+text)
		}
		if i < 0 {
			t.Fatalf("%q isn't in the source", text)
		}
		i += 3
		pos := textpos.Position{Line: strings.Count(pluginUses[:i], "\n"), Character: i - strings.LastIndex(pluginUses[:i], "\n") - 1}
		ctx := sourcectx.Analyze(idx, uri, pluginUses, pos)
		return plugins.NameAt(r, idx, ctx.File, ctx.Offset, func(src string, receiver ast.Expr) string {
			if receiver.Bounds().Text(src) == "$views" {
				return "join"
			}
			return ""
		})
	}
	blocks := PluginType{Dir: "Plugin/Block", Attribute: `Drupal\Core\Block\Attribute\Block`, Annotation: `Drupal\Core\Block\Annotation\Block`}
	for text, want := range map[string]PluginType{
		"create": blocks, "define": blocks, "named": blocks, "any": {}, "view": {Dir: "Plugin/views/join"},
		"element": ElementPlugins, "inner": ElementPlugins, "argument": ElementPlugins, "checkboxes": ElementPlugins,
		"radios": ElementPlugins, "assigned": ElementPlugins,
	} {
		name, ok := at(text, plugins)
		if !ok || name != (PluginName{Type: want, ID: text, Partial: text[:2]}) {
			t.Errorf("%s = %+v %v, want type %+v", text, name, ok, want)
		}
	}
	for _, text := range []string{"other_name", "second", "other_method", "link'", "untyped", "static", "function", "config", "title", "nested", "plain_type", "assigned_title", "appended", "variable", "#type"} {
		if name, ok := at(text, plugins); ok {
			t.Errorf("%s names a plugin: %+v", text, name)
		}
	}
	if _, ok := at("element", nil); ok {
		t.Error("a plugin is named outside Drupal")
	}
}

// Text still being typed: a string that isn't closed yet, or is empty.
func TestElementTypeBeingTyped(t *testing.T) {
	for _, c := range []struct {
		src, id, partial string
		ok               bool
	}{
		{"<?php $a = ['#type' => '|'];", "", "", true},
		{"<?php $a = ['#type' => 'te|xt'];", "text", "te", true},
		{"<?php $a = ['#type' => 'te|", "te", "te", true},
		{"<?php $a = ['#type' => |'text'];", "", "", false},
		{"<?php $a = ['#type' => 'text'|];", "", "", false},
		{"<?php $a = ['#type' => \"te|$x\"];", "", "", false},
		{"<?php $a = ['#type' => 12|3];", "", "", false},
		{"<?php $a = ['#type' => |];", "", "", false},
	} {
		off := strings.Index(c.src, "|")
		src := c.src[:off] + c.src[off+1:]
		idx := symbols.NewIndex()
		ctx := sourcectx.Analyze(idx, "file:///a.php", src, textpos.Position{Character: off})
		id, partial, ok := elementTypeAt(ctx.File.Tree, src, uint32(off))
		if id != c.id || partial != c.partial || ok != c.ok {
			t.Errorf("%s = %q %q %v", c.src, id, partial, ok)
		}
	}
}
