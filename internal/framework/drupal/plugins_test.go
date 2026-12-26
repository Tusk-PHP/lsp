package drupal

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const pluginCore = `<?php
namespace Drupal\Component\Plugin { interface PluginManagerInterface {
    public function createInstance($plugin_id, array $configuration = []);
    public function getDefinition($plugin_id, $exception_on_invalid = TRUE);
    public function hasDefinition($plugin_id);
}
abstract class PluginManagerBase implements PluginManagerInterface {} }
namespace Drupal\Component\Plugin\Attribute {
interface AttributeInterface {}
abstract class AttributeBase implements AttributeInterface {}
class Plugin extends AttributeBase {}
class PluginID extends AttributeBase {} }
namespace Drupal\Component\Annotation {
interface AnnotationInterface {}
class Plugin implements AnnotationInterface {} }
namespace Drupal\Core\Plugin {
class DefaultPluginManager extends \Drupal\Component\Plugin\PluginManagerBase {
    public function __construct($subdir, \Traversable $namespaces, $module_handler, $plugin_interface = NULL, $attribute = NULL, $annotation = NULL) {}
} }
namespace Drupal\Core\Block\Attribute { class Block extends \Drupal\Component\Plugin\Attribute\Plugin {} }
namespace Drupal\Core\Block\Annotation { class Block extends \Drupal\Component\Annotation\Plugin {} }
namespace Drupal\Core\Render\Attribute {
class RenderElement extends \Drupal\Component\Plugin\Attribute\Plugin {}
class FormElement extends RenderElement {} }
namespace Drupal\Core\Render\Annotation {
class RenderElement extends \Drupal\Component\Annotation\Plugin {}
class FormElement extends RenderElement {} }
namespace Drupal\Core\Toolkit\Attribute {
class Toolkit extends \Drupal\Component\Plugin\Attribute\Plugin {}
class Operation extends \Drupal\Component\Plugin\Attribute\Plugin {} }
namespace Drupal\views\Attribute { class ViewsJoin extends \Drupal\Component\Plugin\Attribute\PluginID {} }
`

const pluginManagers = `<?php
namespace Drupal\Core\Block;
use Drupal\Component\Plugin\PluginManagerInterface;
use Drupal\Component\Plugin\PluginManagerBase;
use Drupal\Core\Block\Attribute\Block;
use Drupal\Core\Plugin\DefaultPluginManager;
interface BlockManagerInterface extends PluginManagerInterface {}
class BlockManager extends DefaultPluginManager implements BlockManagerInterface {
    public function __construct(\Traversable $namespaces, $cache, $module_handler) {
        parent::__construct('Plugin/Block', $namespaces, $module_handler, BlockPluginInterface::class, Block::class, 'Drupal\Core\Block\Annotation\Block');
    }
}
class SortedBlockManager extends BlockManager {}
class BlockManagerDecorator implements BlockManagerInterface { public function __construct(private BlockManagerInterface $inner) {} }
class ToolkitManager extends DefaultPluginManager {
    public function __construct(\Traversable $namespaces, $module_handler) {
        parent::__construct('/Plugin/Toolkit', $namespaces, $module_handler, NULL, \Drupal\Core\Toolkit\Attribute\Toolkit::class);
    }
}
class OldManager extends DefaultPluginManager {
    public function __construct(\Traversable $namespaces, $module_handler) {
        $subdir = 'Plugin/Old';
        parent::__construct($subdir, $namespaces, $module_handler, NULL, '\Drupal\old\Annotation\Old');
    }
}
class OrphanManager extends DefaultPluginManager {
    public function __construct($module_handler, $namespaces, $subdir) {
        parent::__construct($subdir, $namespaces, $module_handler);
    }
}
interface LinkManagerInterface extends PluginManagerInterface {}
class LinkManager extends DefaultPluginManager implements LinkManagerInterface {
    public function __construct($module_handler) { $this->moduleHandler = $module_handler; }
}
class BareManager extends PluginManagerBase {}
`

const pluginViewsManagers = `<?php
namespace Drupal\views\Plugin;
use Drupal\Core\Plugin\DefaultPluginManager;
interface TypedManagerInterface extends \Drupal\Component\Plugin\PluginManagerInterface {}
class ViewsHandlerManager extends DefaultPluginManager implements TypedManagerInterface {
    public function __construct($handler_type, \Traversable $namespaces, $module_handler, $attribute = NULL) {
        parent::__construct("Plugin/views/$handler_type", $namespaces, $module_handler, NULL, $attribute);
    }
}
class CompatibleManager extends DefaultPluginManager {
    public function __construct($type, $namespaces, $module_handler, $attribute = NULL) {
        if (!is_subclass_of($attribute, AttributeInterface::class)) {
            $attribute = \Drupal\Core\Block\Attribute\Block::class;
        }
        parent::__construct("Plugin/views/$type", $namespaces, $module_handler, NULL, $attribute);
    }
}
class ConcatManager extends DefaultPluginManager {
    public function __construct(\Traversable $namespaces, $type) {
        parent::__construct('Plugin/views/' . $type, $namespaces, NULL);
    }
}
class JoinManager extends ViewsHandlerManager {
    public function __construct($namespaces) { parent::__construct('join', $namespaces, NULL); }
}
class PassingManager extends ViewsHandlerManager implements TypedManagerInterface {
    public function __construct($type, $namespaces) { parent::__construct($type, $namespaces, NULL, \Drupal\views\Attribute\ViewsJoin::class); }
}
class OtherManager extends ViewsHandlerManager {
    public function __construct($namespaces, $type) { parent::__construct($type, $namespaces, NULL); }
}
`

func pluginClass(namespace, uses, head, name string) string {
	return "<?php\nnamespace " + namespace + ";\n" + uses + "\n" + head + "\nclass " + name + " {\n    const PLUGIN_ID = 'by_constant';\n}\n"
}

var pluginSite = map[string]string{
	"core/stubs.php":    pluginCore,
	"core/managers.php": pluginManagers,
	"core/views.php":    pluginViewsManagers,
	"core/modules/system/src/Plugin/Block/Branding.php":         pluginClass(`Drupal\system\Plugin\Block`, `use Drupal\Core\Block\Attribute\Block;`, "#[Block(\n  id: 'branding',\n  admin_label: new TranslatableMarkup('Branding'),\n)]", "Branding"),
	"core/modules/system/src/Plugin/Block/Menu.php":             pluginClass(`Drupal\system\Plugin\Block`, `use Drupal\Core\Block\Attribute\Block;`, "#[Block(id: 'menu', deriver: MenuDeriver::class)]", "Menu"),
	"core/modules/system/src/Plugin/Block/Constant.php":         pluginClass(`Drupal\system\Plugin\Block`, `use Drupal\Core\Block\Attribute\Block;`, "#[Block(id: self::PLUGIN_ID)]", "Constant"),
	"core/modules/system/src/Plugin/Block/Named.php":            pluginClass(`Drupal\system\Plugin\Block`, `use Drupal\Core\Block\Attribute\Block;`, "#[Block(id: Other::PLUGIN_ID)]", "Named"),
	"modules/old/src/Plugin/Block/Legacy.php":                   pluginClass(`Drupal\old\Plugin\Block`, "", "/**\n * An old block.\n *\n * @Block(\n *   id = \"legacy\",\n *   admin_label = @Translation(\"Legacy\"),\n *   deriver = \"Drupal\\old\\Deriver\"\n * )\n */", "Legacy"),
	"modules/old/src/Plugin/Block/Both.php":                     pluginClass(`Drupal\old\Plugin\Block`, `use Drupal\Core\Block\Attribute\Block;`, "/** @Block(id = \"both\") */\n#[Block('both')]", "Both"),
	"modules/old/src/Plugin/Block/Unrelated.php":                pluginClass(`Drupal\old\Plugin\Block`, "", "/** @SuppressWarnings(\"unrelated\") */\n#[Marker('unrelated')]\n#[Marker]\n#[Marker(label: 'unrelated')]", "Unrelated"),
	"modules/old/src/Plugin/Old/Thing.php":                      pluginClass(`Drupal\old\Plugin\Old`, "", "/** @Old(\"branding\") */", "Thing"),
	"core/lib/Drupal/Core/Render/Element/Textfield.php":         pluginClass(`Drupal\Core\Render\Element`, `use Drupal\Core\Render\Attribute\FormElement;`, "#[FormElement('textfield')]", "Textfield"),
	"modules/old/src/Element/Tree.php":                          pluginClass(`Drupal\old\Element`, "", "/** @FormElement(\"tree\") */", "Tree"),
	"core/modules/views/src/Plugin/views/join/Standard.php":     pluginClass(`Drupal\views\Plugin\views\join`, `use Drupal\views\Attribute\ViewsJoin;`, "#[ViewsJoin(\"standard\")]", "Standard"),
	"core/modules/views/src/Plugin/views/join/Subquery.php":     pluginClass(`Drupal\views\Plugin\views\join`, `use Drupal\views\Attribute\ViewsJoin;`, "#[ViewsJoin(\"subquery\")]", "Subquery"),
	"core/modules/views/src/Plugin/views/filter/Standard.php":   pluginClass(`Drupal\views\Plugin\views\filter`, `use Drupal\Component\Plugin\Attribute\PluginID;`, "#[PluginID(\"standard\")]", "Standard"),
	"modules/kit/src/Plugin/Toolkit/Gd.php":                     pluginClass(`Drupal\kit\Plugin\Toolkit`, `use Drupal\Core\Toolkit\Attribute\Toolkit;`, "#[Toolkit(id: 'gd')]", "Gd"),
	"modules/kit/src/Plugin/Toolkit/Operation/Crop.php":         pluginClass(`Drupal\kit\Plugin\Toolkit\Operation`, `use Drupal\Core\Toolkit\Attribute\Operation;`, "#[Operation(id: 'gd_crop')]", "Crop"),
	"core/modules/block/tests/modules/t/src/Plugin/Block/T.php": pluginClass(`Drupal\t\Plugin\Block`, `use Drupal\Core\Block\Attribute\Block;`, "#[Block(id: 'branding')]", "T"),
	"core/modules/block/tests/modules/t/src/Plugin/Block/U.php": pluginClass(`Drupal\t\Plugin\Block`, `use Drupal\Core\Block\Attribute\Block;`, "#[Block(id: 'only_in_tests')]", "U"),
	"core/modules/block/tests/src/Unit/BlockTest.php":           pluginClass(`Drupal\Tests\block\Unit`, `use Drupal\Core\Block\Attribute\Block;`, "#[Block('tested')]", "BlockTest"),
	"src/NotDrupal.php": pluginClass(`App\Plugin\Block`, `use Drupal\Core\Block\Attribute\Block;`, "#[Block('app')]", "NotDrupal"),
}

func pluginIDs(plugins []Plugin) string {
	var ids []string
	for _, p := range plugins {
		ids = append(ids, p.ID)
	}
	return strings.Join(ids, " ")
}

const blockManager = `Drupal\Core\Block\BlockManager`

func TestPluginsAreFoundInTheirManagersType(t *testing.T) {
	idx, _ := indexTree(t, pluginSite)
	plugins := DiscoverPlugins(idx)
	for _, c := range []struct{ manager, argument, id, class string }{
		{blockManager, "", "branding", `Drupal\system\Plugin\Block\Branding`},
		{`\` + blockManager, "", "branding", `Drupal\system\Plugin\Block\Branding`},
		{blockManager, "", "branding", `Drupal\system\Plugin\Block\Branding`},
		{`Drupal\Core\Block\SortedBlockManager`, "", "branding", `Drupal\system\Plugin\Block\Branding`},
		{`Drupal\Core\Block\BlockManagerInterface`, "", "branding", `Drupal\system\Plugin\Block\Branding`},
		{blockManager, "", "legacy", `Drupal\old\Plugin\Block\Legacy`},
		{blockManager, "", "both", `Drupal\old\Plugin\Block\Both`},
		{blockManager, "", "by_constant", `Drupal\system\Plugin\Block\Constant`},
		{blockManager, "", "only_in_tests", `Drupal\t\Plugin\Block\U`},
		// A derivative is found through the plugin that derives it.
		{blockManager, "", "menu:main", `Drupal\system\Plugin\Block\Menu`},
		{blockManager, "", "legacy:one:two", `Drupal\old\Plugin\Block\Legacy`},
		{blockManager, "", "branding:main", ""},
		{blockManager, "", ":main", ""},
		{blockManager, "", "BRANDING", ""},
		{blockManager, "", "missing", ""},
		{blockManager, "", "unrelated", ""},
		{blockManager, "", "tested", ""},
		{blockManager, "", "app", ""},
		{blockManager, "", "textfield", ""},
		// The same id in another type.
		{`Drupal\Core\Block\OldManager`, "", "branding", `Drupal\old\Plugin\Old\Thing`},
		{`Drupal\Core\Block\ToolkitManager`, "", "gd", `Drupal\kit\Plugin\Toolkit\Gd`},
		{`Drupal\Core\Block\ToolkitManager`, "", "gd_crop", ""},
		// Managers of one type or another, by their first argument.
		{`Drupal\views\Plugin\ViewsHandlerManager`, "", "standard", ""},
		{`Drupal\views\Plugin\ViewsHandlerManager`, "", "subquery", `Drupal\views\Plugin\views\join\Subquery`},
		{`Drupal\views\Plugin\ViewsHandlerManager`, "join", "standard", `Drupal\views\Plugin\views\join\Standard`},
		{`Drupal\views\Plugin\ViewsHandlerManager`, "filter", "standard", `Drupal\views\Plugin\views\filter\Standard`},
		{`Drupal\views\Plugin\ViewsHandlerManager`, "fil", "standard", ""},
		{`Drupal\views\Plugin\JoinManager`, "", "standard", `Drupal\views\Plugin\views\join\Standard`},
		{`Drupal\views\Plugin\PassingManager`, "join", "standard", `Drupal\views\Plugin\views\join\Standard`},
		{`Drupal\views\Plugin\PassingManager`, "", "standard", ""},
		// What the constructor assigns only sometimes says nothing.
		{`Drupal\views\Plugin\CompatibleManager`, "join", "standard", `Drupal\views\Plugin\views\join\Standard`},
		// The type isn't the first argument, so what that is says nothing.
		{`Drupal\views\Plugin\ConcatManager`, "join", "standard", ""},
		{`Drupal\views\Plugin\ConcatManager`, "join", "subquery", `Drupal\views\Plugin\views\join\Subquery`},
		{`Drupal\views\Plugin\OtherManager`, "join", "standard", ""},
		// The managers of one interface have the start of their folders in common.
		{`Drupal\views\Plugin\TypedManagerInterface`, "filter", "standard", ""},
		{`Drupal\views\Plugin\TypedManagerInterface`, "", "subquery", `Drupal\views\Plugin\views\join\Subquery`},
		// The type can't be told.
		{`Drupal\Component\Plugin\PluginManagerInterface`, "", "branding", ""},
		{`Drupal\Core\Plugin\DefaultPluginManager`, "", "subquery", ""},
		{`Drupal\Core\Block\OrphanManager`, "", "subquery", ""},
		{`Drupal\Core\Block\BareManager`, "", "subquery", ""},
		{`Drupal\Core\Block\MissingManager`, "", "subquery", ""},
	} {
		typ, ok := plugins.ManagedType(idx, []string{c.manager}, c.argument)
		if !ok {
			t.Errorf("%s finds its plugins in classes", c.manager)
		}
		if got, _ := plugins.Find(idx, typ, c.id); got.Class != c.class {
			t.Errorf("%s(%s) %q = %q, want %q", c.manager, c.argument, c.id, got.Class, c.class)
		}
	}
	for _, manager := range []string{`Drupal\Core\Block\LinkManager`, `Drupal\Core\Block\LinkManagerInterface`} {
		if _, ok := plugins.ManagedType(idx, []string{manager}, ""); ok {
			t.Errorf("%s doesn't find its plugins in classes", manager)
		}
	}
}

func TestElementPlugins(t *testing.T) {
	idx, _ := indexTree(t, pluginSite)
	plugins := DiscoverPlugins(idx)
	for id, class := range map[string]string{"textfield": `Drupal\Core\Render\Element\Textfield`, "tree": `Drupal\old\Element\Tree`, "branding": ""} {
		if got, _ := plugins.Find(idx, ElementPlugins, id); got.Class != class {
			t.Errorf("%s = %q, want %q", id, got.Class, class)
		}
	}
}

func TestPluginsStartingWith(t *testing.T) {
	idx, root := indexTree(t, pluginSite)
	plugins := DiscoverPlugins(idx)
	source := symbols.PathToURI(filepath.Join(root, "modules/old/src/A.php"))
	test := symbols.PathToURI(filepath.Join(root, "modules/old/tests/src/A.php"))
	blocks, _ := plugins.ManagedType(idx, []string{blockManager}, "")
	for _, c := range []struct {
		typ         PluginType
		partial, in string
		want        string
	}{
		{blocks, "", source, "both branding by_constant legacy menu"},
		{blocks, "", test, "both branding by_constant legacy menu only_in_tests"},
		{blocks, "B", source, "both branding by_constant"},
		{ElementPlugins, "", source, "textfield tree"},
		// Every plugin when the type isn't known, each id once.
		{PluginType{}, "", source, "both branding by_constant gd gd_crop legacy menu standard subquery textfield tree"},
	} {
		if got := pluginIDs(plugins.StartingWith(idx, c.typ, c.partial, c.in)); got != c.want {
			t.Errorf("%+v %q = %q, want %q", c.typ, c.partial, got, c.want)
		}
	}
}

func TestPluginsFollowTheirFiles(t *testing.T) {
	idx, root := indexTree(t, pluginSite)
	plugins := NewPlugins()
	plugins.Scan(idx)
	find := func(id string) string {
		typ, _ := plugins.ManagedType(idx, []string{blockManager}, "")
		found, _ := plugins.Find(idx, typ, id)
		return found.Class
	}
	index := func(name, src string) string {
		uri := symbols.PathToURI(filepath.Join(root, name))
		idx.IndexFile(uri, src)
		plugins.UpdateFile(idx, uri)
		return uri
	}
	const branding = "core/modules/system/src/Plugin/Block/Branding.php"
	index(branding, strings.Replace(pluginSite[branding], "'branding'", "'renamed'", 1))
	if got := find("renamed"); got != `Drupal\system\Plugin\Block\Branding` {
		t.Errorf("renamed = %q", got)
	}
	if got := find("branding"); got != `Drupal\t\Plugin\Block\T` {
		t.Errorf("branding = %q, want the one left", got)
	}
	uri := index("modules/new/src/Plugin/Block/Added.php", pluginClass(`Drupal\new\Plugin\Block`, `use Drupal\Core\Block\Attribute\Block;`, "#[Block('added')]", "Added"))
	if got := find("added"); got != `Drupal\new\Plugin\Block\Added` {
		t.Errorf("added = %q", got)
	}
	idx.RemoveFile(uri)
	plugins.UpdateFile(idx, uri)
	if got := find("added"); got != "" {
		t.Errorf("after its file was deleted, added = %q", got)
	}
	// The manager reads another folder now.
	manager := index("core/managers.php", strings.Replace(pluginManagers, "'Plugin/Block'", "'Plugin/Tile'", 1))
	if got := find("renamed"); got != "" {
		t.Errorf("blocks aren't found in Plugin/Tile, got %q", got)
	}
	idx.RemoveFile(manager)
	plugins.UpdateFile(idx, manager)
	if typ, _ := plugins.ManagedType(idx, []string{blockManager}, ""); typ != (PluginType{}) {
		t.Errorf("a deleted manager has type %+v", typ)
	}
	index("src/Plain.php", "<?php\nclass Plain {}\n")
}

func TestPluginsScanKeepsFilesUpdatedMeanwhile(t *testing.T) {
	idx, root := indexTree(t, pluginSite)
	plugins := NewPlugins()
	const branding = "core/modules/system/src/Plugin/Block/Branding.php"
	uri := symbols.PathToURI(filepath.Join(root, branding))
	scan := plugins.scans.Begin(&plugins.mu)
	found := DiscoverPlugins(idx)
	idx.IndexFile(uri, strings.Replace(pluginSite[branding], "'branding'", "'renamed'", 1))
	plugins.UpdateFile(idx, uri)
	plugins.finishScan(scan, found, idx)
	typ, _ := plugins.ManagedType(idx, []string{blockManager}, "")
	if got, _ := plugins.Find(idx, typ, "renamed"); got.Class != `Drupal\system\Plugin\Block\Branding` {
		t.Errorf("the plugin renamed during the scan = %q", got.Class)
	}
	if got, _ := plugins.Find(idx, typ, "branding"); got.Class != `Drupal\t\Plugin\Block\T` {
		t.Errorf("branding = %q, want the one left", got.Class)
	}
}

func TestNoPlugins(t *testing.T) {
	var none *Plugins
	idx := symbols.NewIndex()
	none.Scan(idx)
	none.UpdateFile(idx, "file:///a.php")
	if _, ok := none.Find(idx, ElementPlugins, "textfield"); ok {
		t.Error("found a plugin outside Drupal")
	}
}

// What a manager's constructor passes its parent, however it is written.
func TestManagerConstructors(t *testing.T) {
	unknown := PluginType{}
	for args, want := range map[string]PluginType{
		`'Plugin/A'`:                       {Dir: "Plugin/A"},
		`'\\Plugin\\A\\'`:                  {Dir: "Plugin/A"},
		`'Plugin/A', $n, $m, NULL, $x, $y`: {Dir: "Plugin/A"},
		`'Plugin/A', $n, $m, NULL, Known::NAME, '\Drupal\a\Annotation\A'`: {Dir: "Plugin/A", Annotation: `Drupal\a\Annotation\A`},
		`"Plugin/$type"`:       {Dir: "Plugin/", open: true, byArgument: true},
		`"Plugin/{$other}"`:    {Dir: "Plugin/", open: true},
		`'Plugin/' . $type`:    {Dir: "Plugin/", open: true, byArgument: true},
		`"Plugin/$type/a"`:     unknown,
		`"$type$other"`:        unknown,
		`$type`:                unknown,
		`$prefix . $type`:      unknown,
		`'Plugin/' . f($type)`: unknown,
		`self::FOLDER`:         unknown,
		`FALSE`:                unknown,
		``:                     unknown,
	} {
		files := map[string]string{"core.php": pluginCore, "manager.php": "<?php\nnamespace Drupal\\a;\nclass Manager extends \\Drupal\\Core\\Plugin\\DefaultPluginManager {\n    public function __construct($type, $other) {\n        PARENT::__construct(" + args + ");\n    }\n}\n"}
		idx, _ := indexTree(t, files)
		if got, ok := NewPlugins().ManagedType(idx, []string{`Drupal\a\Manager`}, ""); got != want || !ok {
			t.Errorf("parent::__construct(%s) = %+v %v, want %+v", args, got, ok, want)
		}
	}
}

func TestManagersOfOneInterface(t *testing.T) {
	manager := func(name, folder string) string {
		return "class " + name + " extends \\Drupal\\Core\\Plugin\\DefaultPluginManager implements ManagerInterface {\n    public function __construct($type) { parent::__construct(" + folder + "); }\n}\n"
	}
	for _, c := range []struct {
		managers string
		want     PluginType
	}{
		{manager("A", "'Plugin/A'") + manager("B", "'Plugin/A'"), PluginType{Dir: "Plugin/A"}},
		{manager("A", "'Plugin/A'") + manager("B", "'Plugin/B'"), PluginType{}},
		{manager("A", `"Plugin/$type"`) + manager("B", "'Plugin/B'"), PluginType{Dir: "Plugin/", open: true}},
		{manager("A", "'Plugin/A'") + manager("B", `"Plugin/$type"`), PluginType{Dir: "Plugin/", open: true}},
		{manager("A", "'Plugin/A'") + "abstract class B implements ManagerInterface {}\n", PluginType{Dir: "Plugin/A"}},
		{"", PluginType{}},
	} {
		idx, _ := indexTree(t, map[string]string{"core.php": pluginCore, "managers.php": "<?php\nnamespace Drupal\\a;\ninterface ManagerInterface extends \\Drupal\\Component\\Plugin\\PluginManagerInterface {}\n" + c.managers})
		if got, ok := NewPlugins().ManagedType(idx, []string{`Drupal\a\ManagerInterface`}, ""); got != c.want || !ok {
			t.Errorf("%s= %+v %v, want %+v", c.managers, got, ok, c.want)
		}
	}
}

func TestDiscoveryFolder(t *testing.T) {
	for fqn, want := range map[string]string{
		`Drupal\system\Plugin\Block\Branding`:                 "Plugin/Block",
		`Drupal\node\Entity\Node`:                             "Entity",
		`Drupal\Core\Field\Plugin\Field\FieldType\StringItem`: "Plugin/Field/FieldType",
		`Drupal\Core\Entity\Entity\EntityViewDisplay`:         "Entity",
		`Drupal\Core\Plugin\Plugin\DataType\Map`:              "Plugin/DataType",
		// A namespace its manager adds, below the component's.
		`Drupal\Core\Config\Action\Plugin\ConfigAction\EntityCreate`: "Plugin/ConfigAction",
		`Drupal\system\SystemManager`:                                "",
		`Drupal\Core\Url`:                                            "",
		`Drupal\Core\Block\BlockManager`:                             "",
		`Drupal\Tests\system\Kernel\BlockTest`:                       "",
		`Drupal\Broken`:                                              "",
		`Drupal`:                                                     "",
		`App\Plugin\Block\Branding`:                                  "",
	} {
		if got := discoveryFolder(fqn); got != want {
			t.Errorf("%s = %q, want %q", fqn, got, want)
		}
	}
}

func TestAnnotations(t *testing.T) {
	for _, c := range []struct {
		doc  string
		want []annotation
	}{
		{"/** @Block(\"a\") */", []annotation{{name: "Block", id: "a"}}},
		{"/**\n * @Block(\n *   label = @Translation(\"L\", context = \"id\"),\n *   id = \"a\",\n *   forms = { \"id\" = \"x\", \"add\" = \"Y\" },\n * )\n * @Other(id = \"b\", deriver = \"D\")\n */", []annotation{{name: "Block", id: "a"}, {name: "Other", id: "b", derives: true}}},
		{"/** @Block(admin_label = \"He said \"\"hi\"\"\", id = \"a\") */", []annotation{{name: "Block", id: "a"}}},
		{"/**\r\n * @\\Drupal\\x\\Block(id = \"a\")\r\n */", []annotation{{name: "Block", id: "a"}}},
		{"/** @E(id = \"a\", links = {\n * \"edit-form\" = \"/a\", canonical = \"/b\" }) */", []annotation{{name: "E", id: "a", links: []string{"edit_form", "canonical"}}}},
		{"/** See @Block(\"a\"). */", nil},
		{"/** @see Block(\"a\") */", nil},
		{"/** @Block */", nil},
		{"/** @Block() */", nil},
		{"/** @Block(label = \"a\") */", nil},
		{"/** @Block(id = \"a\"", nil},
		{"/** @Block(id = \"a", nil},
		{"/** @", nil},
		{"", nil},
	} {
		if got := annotationsIn(c.doc); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q = %+v, want %+v", c.doc, got, c.want)
		}
	}
}

func BenchmarkHostileAnnotations(b *testing.B) {
	for name, doc := range map[string]string{
		"unclosed": "/**\n" + strings.Repeat(" * @Block(id = \"a\n", 50_000),
		"nested":   "/**\n * @Block(" + strings.Repeat("{(", 200_000),
	} {
		b.Run(name, func(b *testing.B) {
			b.SetBytes(int64(len(doc)))
			for b.Loop() {
				annotationsIn(doc)
			}
		})
	}
}
