package drupal

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// entityAPI is the part of core's entity API storage is typed through, as
// core documents it.
const entityAPI = `<?php
namespace Drupal\Component\Plugin { interface PluginManagerInterface { public function getDefinition($plugin_id); } }
namespace Drupal\Component\Plugin\Attribute { interface AttributeInterface {} class Plugin implements AttributeInterface {} }
namespace Drupal\Component\Annotation { interface AnnotationInterface {} }
namespace Drupal\Core\Entity\Attribute {
class EntityType extends \Drupal\Component\Plugin\Attribute\Plugin {}
class ContentEntityType extends EntityType {}
class ConfigEntityType extends EntityType {}
class Bundle extends ContentEntityType {} }
namespace Drupal\Core\Entity\Annotation {
class EntityType implements \Drupal\Component\Annotation\AnnotationInterface {}
class ContentEntityType extends EntityType {}
class ConfigEntityType extends EntityType {} }
namespace Drupal\Core\Entity {
interface EntityInterface {}
interface EntityTypeManagerInterface extends \Drupal\Component\Plugin\PluginManagerInterface {
  /** @return \Drupal\Core\Entity\EntityStorageInterface */
  public function getStorage($entity_type_id);
  public function getListBuilder($entity_type_id);
  public function getViewBuilder($entity_type_id);
  public function getAccessControlHandler($entity_type_id);
  public function getFormObject($entity_type_id, $operation);
  public function getHandler($entity_type_id, $handler_type);
  public function hasHandler($entity_type_id, $handler_type);
  public function getRouteProviders($entity_type_id);
}
interface EntityStorageInterface {
  /** @return \Drupal\Core\Entity\EntityInterface|null */
  public function load($id);
  /** @return \Drupal\Core\Entity\EntityInterface[] */
  public function loadMultiple(?array $ids = NULL);
  /** @return \Drupal\Core\Entity\EntityInterface|null */
  public function loadUnchanged($id);
  /** @return \Drupal\Core\Entity\EntityInterface[] */
  public function loadByProperties(array $values = []);
  /** @return \Drupal\Core\Entity\EntityInterface */
  public function create(array $values = []);
  /** @return \Drupal\Core\Entity\Query\QueryInterface */
  public function getQuery($conjunction = 'AND');
}
interface RevisionableStorageInterface extends EntityStorageInterface {
  /** @return \Drupal\Core\Entity\RevisionableInterface|null */
  public function loadRevision($revision_id);
}
abstract class EntityStorageBase implements EntityStorageInterface {
  /** {@inheritdoc} */
  public function load($id) {}
  /** {@inheritdoc} */
  public function loadMultiple(?array $ids = NULL) {}
} }
namespace Drupal\Core\Entity\Sql { class SqlContentEntityStorage extends \Drupal\Core\Entity\EntityStorageBase implements \Drupal\Core\Entity\RevisionableStorageInterface {
  /** {@inheritdoc} */
  public function loadRevision($revision_id) {}
} }
namespace Drupal\Core\Config\Entity { class ConfigEntityStorage extends \Drupal\Core\Entity\EntityStorageBase {} }
`

const entityNode = `<?php
namespace Drupal\node\Entity;
use Drupal\Core\Entity\Attribute\ContentEntityType;
use Drupal\node\NodeStorage;
#[ContentEntityType(id: 'node', handlers: ['storage' => NodeStorage::class])]
class Node implements \Drupal\Core\Entity\EntityInterface {}
`

var entitySite = map[string]string{
	"core/lib/Drupal/Core/Entity/api.php": entityAPI,
	"core/modules/node/src/NodeStorage.php": `<?php
namespace Drupal\node;
class NodeStorage extends \Drupal\Core\Entity\Sql\SqlContentEntityStorage {
  /** @return int[] */
  public function revisionIds() {}
  public function loadByProperties(array $values = []): array {}
}
`,
	"core/modules/node/src/Entity/Node.php": entityNode,
	// A bundle class isn't an entity type, whatever its first argument is.
	"core/modules/article/src/Entity/Article.php": "<?php\nnamespace Drupal\\article\\Entity;\nuse Drupal\\Core\\Entity\\Attribute\\Bundle;\n#[Bundle('node', 'article')]\nclass Article extends \\Drupal\\node\\Entity\\Node {}\n",
	"modules/shop/src/Entity/types.php": `<?php
namespace Drupal\shop\Entity;
use Drupal\Core\Entity\Attribute\ConfigEntityType;
use Drupal\Core\Entity\Attribute\ContentEntityType;
use Drupal\Core\Entity\Attribute\EntityType;
#[ContentEntityType(id: 'shop_order')]
class Order {}
#[ConfigEntityType(id: 'shop_tax', handlers: ['unnamed', 'form' => ['add' => 'Drupal\shop\TaxForm']])]
class Tax {}
#[EntityType(id: 'shop_other')]
class Other {}
#[ContentEntityType(id: 'shop_constant', handlers: self::HANDLERS)]
class Constant {}
#[ContentEntityType(id: 'shop_dynamic', handlers: ['storage' => self::STORAGE])]
class Dynamic {}
#[ContentEntityType(id: 'shop_missing', handlers: ['storage' => MissingStorage::class])]
class Missing {}
/** @ContentEntityType(id = "old_order", handlers = { "storage" = "Drupal\node\NodeStorage" }) */
class OldOrder {}
/** @ContentEntityType(id = "old_line") */
class OldLine {}
/** @ConfigEntityType(id = "old_tax") */
class OldTax {}
/** @EntityType(id = "old_other") */
class OldOther {}
`,
}

// The storage of an entity type is the class its handlers declare, or the
// one Drupal gives its kind of entity type; where that can't be told, any
// storage.
func TestEntityStorage(t *testing.T) {
	_, index := writeSite(t, entitySite)
	plugins := DiscoverPlugins(index)
	const (
		node, content, config, any = `Drupal\node\NodeStorage`, `Drupal\Core\Entity\Sql\SqlContentEntityStorage`,
			`Drupal\Core\Config\Entity\ConfigEntityStorage`, `Drupal\Core\Entity\EntityStorageInterface`
		shop = `Drupal\shop\Entity\`
	)
	for id, want := range map[string][2]string{
		"node":          {node, `Drupal\node\Entity\Node`},
		"shop_order":    {content, shop + "Order"},
		"shop_tax":      {config, shop + "Tax"},
		"shop_other":    {any, shop + "Other"},
		"shop_constant": {any, shop + "Constant"},
		"shop_dynamic":  {any, shop + "Dynamic"},
		"shop_missing":  {any, shop + "Missing"},
		"old_order":     {node, shop + "OldOrder"},
		"old_line":      {content, shop + "OldLine"},
		"old_tax":       {config, shop + "OldTax"},
		"old_other":     {any, shop + "OldOther"},
	} {
		for range 2 { // read, then remembered
			if storage, entity, ok := plugins.EntityStorage(index, id); !ok || storage != want[0] || entity != want[1] {
				t.Errorf("%s = %q, %q, %v; want %q", id, storage, entity, ok, want)
			}
		}
	}
	for _, id := range []string{"missing", "", "node:article"} {
		if storage, entity, ok := plugins.EntityStorage(index, id); ok {
			t.Errorf("%q has a storage: %q of %q", id, storage, entity)
		}
	}
}

// The storage follows the entity class as it is edited and deleted.
func TestEntityStorageFollowsItsFile(t *testing.T) {
	root, index := writeSite(t, entitySite)
	plugins := DiscoverPlugins(index)
	uri := symbols.PathToURI(root + "/core/modules/node/src/Entity/Node.php")
	expect := func(when, want string) {
		t.Helper()
		if storage, _, _ := plugins.EntityStorage(index, "node"); storage != want {
			t.Errorf("%s, the storage is %q, want %q", when, storage, want)
		}
	}
	expect("at first", `Drupal\node\NodeStorage`)
	index.IndexFile(uri, strings.Replace(entityNode, "handlers: ['storage' => NodeStorage::class]", "", 1))
	plugins.UpdateFile(index, uri)
	expect("without a handler", `Drupal\Core\Entity\Sql\SqlContentEntityStorage`)
	index.IndexFile(uri, entityNode)
	plugins.UpdateFile(index, uri)
	expect("once it is back", `Drupal\node\NodeStorage`)
	index.RemoveFile(uri)
	expect("before its class is known to be gone", `Drupal\Core\Entity\EntityStorageInterface`)
	plugins.UpdateFile(index, uri)
	expect("without its class", "")
}

const entityUses = `<?php
namespace Drupal\shop;
use Drupal\Core\Entity\EntityTypeManagerInterface;
class Uses {
  public function run(EntityTypeManagerInterface $etm, ?EntityTypeManagerInterface $maybe, EntityTypeManagerInterface|Uses $either, Uses $other, $untyped, $id) {
    CODE;
  }
  public function getStorage($id): self {}
}
`

// typeOfCode is the type of code's outermost expression, read in run().
func typeOfCode(t *testing.T, r *resolve.Resolver, code string) string {
	t.Helper()
	file := parser.ParseFile(strings.Replace(entityUses, "CODE", "return "+code, 1), token.Latest)
	var value ast.Expr
	ast.Walk(file.Tree, func(n ast.Node) bool {
		if ret, ok := n.(*ast.Return); ok {
			value = ret.Value
		}
		return true
	})
	if value == nil {
		t.Fatalf("%s returns nothing", code)
	}
	return r.NodeType(file, value).FullString()
}

func TestStorageTypes(t *testing.T) {
	_, index := writeSite(t, entitySite)
	index.SetTemplateMappings(StorageMappings())
	index.IndexFile("file:///Uses.php", strings.Replace(entityUses, "CODE", "", 1))
	plugins := DiscoverPlugins(index)
	engine := resolve.NewEngine(index)
	engine.ContainerCall = func(r *resolve.Resolver, src string, file *parser.FileNode, call ast.Expr) (resolve.ResolvedType, bool) {
		return plugins.StorageType(r, index, src, file, call)
	}
	const (
		node    = `Drupal\node\Entity\Node`
		storage = `Drupal\node\NodeStorage<` + node + `>`
		any     = `Drupal\Core\Entity\EntityStorageInterface`
		self    = `Drupal\shop\Uses`
	)
	for code, want := range map[string]string{
		`$etm->getStorage('node')`:                       storage,
		`$etm->getStorage(entity_type_id: 'node')`:       storage,
		`$etm->GETSTORAGE("node")`:                       storage,
		`$maybe?->getStorage('node')`:                    storage,
		`$etm->getStorage('node')->load(1)`:              "?" + node,
		`$etm->getStorage('node')->loadUnchanged(1)`:     "?" + node,
		`$etm->getStorage('node')->loadRevision(1)`:      "?" + node,
		`$etm->getStorage('node')->create([])`:           node,
		`$etm->getStorage('node')->loadMultiple()`:       "array<array-key, " + node + ">",
		`$etm->getStorage('node')->loadByProperties([])`: "array<array-key, " + node + ">",
		`$etm->getStorage('node')->loadMultiple()[3]`:    node,
		`$etm->getStorage('node')->revisionIds()`:        "array<int, int>",
		`$etm->getStorage('node')->getQuery()`:           `Drupal\Core\Entity\Query\QueryInterface`,
		`$etm->getStorage('shop_tax')->load('x')`:        `?Drupal\shop\Entity\Tax`,
		`$etm->getStorage('shop_missing')->load('x')`:    `?Drupal\shop\Entity\Missing`,
		`$etm->getStorage('missing')`:                    any,
		`$etm->getStorage('missing')->load(1)`:           `?Drupal\Core\Entity\EntityInterface`,
		`$etm->getStorage($id)`:                          any,
		`$etm->getStorage()`:                             any,
		`$etm->getStorage(other: 'node')`:                any,
		`$other->getStorage('node')`:                     self,
		`$untyped->getStorage('node')`:                   "",
		`EntityTypeManagerInterface::getStorage('node')`: any,
		`$etm->getStorage(...)`:                          `Closure(mixed): ` + any,
	} {
		if got := typeOfCode(t, engine.Resolver(), code); got != want {
			t.Errorf("%s = %q, want %q", code, got, want)
		}
	}
	if got := typeOfCode(t, engine.Resolver(), `$either->getStorage('node')`); strings.Contains(got, "NodeStorage") {
		t.Errorf("a call on another class too = %q", got)
	}
	plugins = nil
	if got := typeOfCode(t, engine.Resolver(), `$etm->getStorage('node')`); got != any {
		t.Errorf("without plugins, the storage = %q", got)
	}
}

// The ids an entity type manager's methods take name entity types.
func TestEntityTypeIDAt(t *testing.T) {
	_, index := writeSite(t, entitySite)
	plugins := DiscoverPlugins(index)
	for code, want := range map[string]bool{
		`$etm->getStorage('no|de')`:                 true,
		`$etm->getStorage(entity_type_id: 'no|de')`: true,
		`$etm->getDefinition('no|de')`:              true,
		`$etm->getListBuilder('no|de')`:             true,
		`$etm->getViewBuilder('no|de')`:             true,
		`$etm->getAccessControlHandler('no|de')`:    true,
		`$etm->getFormObject('no|de', 'default')`:   true,
		`$etm->getHandler('no|de', 'storage')`:      true,
		`$etm->hasHandler('no|de', 'storage')`:      true,
		`$etm->getRouteProviders('no|de')`:          true,
		`$etm->getFormObject('node', 'no|de')`:      false,
		`$etm->clear('no|de')`:                      false,
		`$other->getStorage('no|de')`:               false,
		`$untyped->getStorage('no|de')`:             false,
	} {
		src := strings.Replace(entityUses, "CODE", code, 1)
		off := strings.Index(src, "|de'")
		src = src[:off] + src[off+1:]
		index.IndexFile("file:///Uses.php", src)
		line := strings.Count(src[:off], "\n")
		ctx := sourcectx.Analyze(index, "file:///Uses.php", src, textpos.Position{Line: line, Character: off - strings.LastIndex(src[:off], "\n") - 1})
		name, ok := plugins.NameAt(resolve.NewResolver(index), index, ctx.File, ctx.Offset, func(string, ast.Expr) string { return "" })
		if ok != want || ok && name != (PluginName{Type: EntityTypes, ID: "node", Partial: "no"}) {
			t.Errorf("%s = %+v, %v", code, name, ok)
		}
	}
	if ids := pluginIDs(plugins.StartingWith(index, EntityTypes, "nod", "")); strings.Contains(ids, "Article") || !strings.Contains(ids, "node") {
		t.Errorf("entity types starting with nod = %s", ids)
	}
}

func BenchmarkEntityStorage(b *testing.B) {
	_, index := writeSite(b, entitySite)
	plugins := DiscoverPlugins(index)
	for _, id := range []string{"node", "old_order"} {
		b.Run(id, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, _, ok := plugins.EntityStorage(index, id); !ok {
					b.Fatal("no storage")
				}
			}
		})
	}
}
