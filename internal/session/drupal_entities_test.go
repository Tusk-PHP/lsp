package session

import (
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
)

const drupalEntityPage = `<?php
namespace Drupal\shop\Controller;
use Drupal\Core\Controller\ControllerBase;
use Drupal\Core\Entity\EntityTypeManagerInterface;
use Drupal\node\Entity\Node;

class NewsController extends ControllerBase {
    public function __construct(protected EntityTypeManagerInterface $manager) {}
    public function page($nid) {
        $node = \Drupal::entityTypeManager()->getStorage('node')->load($nid);
        $node->getTitle();
        \Drupal::service('entity_type.manager')->getStorage('node')->create(['type' => 'news'])->getTitle();
        $this->manager->getStorage('node')->loadUnchanged($nid)->getTitle();
        $storage = $this->entityTypeManager()->getStorage('node');
        foreach ($storage->loadByProperties(['type' => 'news']) as $item) {
            $item->getTitle();
        }
        $all = $storage->loadMultiple();
        $all[1]->getTitle();
        Node::load($nid)->getTitle();
        foreach (Node::loadMultiple() as $static) {
            $static->getTitle();
        }
        $node->get('field_x')->first();
        $this->entityTypeManager()->getStorage('missing')->load(1)->get('x');
        $this->entityTypeManager()->getListBuilder('node');
    }
}
`

var drupalEntitySite = map[string]string{
	"core/lib/Drupal.php": "<?php\nclass Drupal {\n    public static function service($id) {}\n    /** @return \\Drupal\\Core\\Entity\\EntityTypeManagerInterface */\n    public static function entityTypeManager() {}\n}\n",
	"core/lib/Drupal/Core/stubs.php": `<?php
namespace Drupal\Core\Entity\Attribute { class EntityType {} class ContentEntityType extends EntityType {} class ConfigEntityType extends EntityType {} }
namespace Drupal\Core\Controller { class ControllerBase { /** @return \Drupal\Core\Entity\EntityTypeManagerInterface */ protected function entityTypeManager() {} } }
namespace Drupal\Core\Field { interface FieldItemListInterface { public function first(); } }
namespace Drupal\Core\Entity {
interface EntityTypeManagerInterface { /** @return EntityStorageInterface */ public function getStorage($entity_type_id); public function getListBuilder($entity_type_id); }
class EntityTypeManager implements EntityTypeManagerInterface { /** {@inheritdoc} */ public function getStorage($entity_type_id) {} public function getListBuilder($entity_type_id) {} }
interface EntityInterface {
    /** @return static|null */
    public static function load($id);
    /** @return static[] */
    public static function loadMultiple(?array $ids = NULL);
}
interface EntityStorageInterface {
    /** @return EntityInterface|null */
    public function load($id);
    /** @return EntityInterface|null */
    public function loadUnchanged($id);
    /** @return EntityInterface[] */
    public function loadMultiple(?array $ids = NULL);
    /** @return EntityInterface[] */
    public function loadByProperties(array $values = []);
    /** @return EntityInterface */
    public function create(array $values = []);
}
abstract class ContentEntityBase implements EntityInterface {
    /** {@inheritdoc} */
    public static function load($id) {}
    /** {@inheritdoc} */
    public static function loadMultiple(?array $ids = NULL) {}
    /** @return \Drupal\Core\Field\FieldItemListInterface */
    public function get($field_name) {}
} }
namespace Drupal\Core\Entity\Sql { class SqlContentEntityStorage implements \Drupal\Core\Entity\EntityStorageInterface {
    /** {@inheritdoc} */
    public function load($id) {}
    /** {@inheritdoc} */
    public function loadUnchanged($id) {}
    /** {@inheritdoc} */
    public function loadMultiple(?array $ids = NULL) {}
    /** {@inheritdoc} */
    public function loadByProperties(array $values = []) {}
    /** {@inheritdoc} */
    public function create(array $values = []) {}
} }
`,
	"core/core.services.yml":                         "services:\n  entity_type.manager:\n    class: Drupal\\Core\\Entity\\EntityTypeManager\n",
	"core/modules/node/src/Entity/Node.php":          "<?php\nnamespace Drupal\\node\\Entity;\nuse Drupal\\Core\\Entity\\Attribute\\ContentEntityType;\n#[ContentEntityType(id: 'node')]\nclass Node extends \\Drupal\\Core\\Entity\\ContentEntityBase {\n    public function getTitle() {}\n}\n",
	"core/modules/node/src/Entity/NodeType.php":      "<?php\nnamespace Drupal\\node\\Entity;\nuse Drupal\\Core\\Entity\\Attribute\\ConfigEntityType;\n#[ConfigEntityType(id: 'node_type')]\nclass NodeType {}\n",
	"modules/shop/src/Controller/NewsController.php": drupalEntityPage,
}

// An entity is typed from the id its storage is looked up by, however the
// entity type manager is reached, and an unknown id is left alone.
func TestDrupalEntities(t *testing.T) {
	s, root := openProject(t, drupalEntitySite)
	uri := siteURI(root, "modules/shop/src/Controller/NewsController.php")
	const title, node = "core/modules/node/src/Entity/Node.php:5", "core/modules/node/src/Entity/Node.php:4"
	for anchor, want := range map[string]string{
		"$node->getT":                         title,
		"['type' => 'news'])->getT":           title,
		"loadUnchanged($nid)->getT":           title,
		"$item->getT":                         title,
		"$all[1]->getT":                       title,
		"Node::load($nid)->getT":              title,
		"$static->getT":                       title,
		"get('field_x')->fir":                 "core/lib/Drupal/Core/stubs.php:3",
		"entityTypeManager()->getStorage('no": node,
		"getListBuilder('no":                  node,
	} {
		loc := s.Analyzer().FindDefinition(uri, drupalEntityPage, positionOf(t, drupalEntityPage, anchor, len(anchor)))
		if loc == nil {
			t.Errorf("%s: no definition", anchor)
		} else if got := locationNames(t, root, []protocol.Location{*loc}); got[0] != want {
			t.Errorf("%s: definition = %s, want %s", anchor, got[0], want)
		}
	}
	const miss = "getStorage('miss"
	if loc := s.Analyzer().FindDefinition(uri, drupalEntityPage, positionOf(t, drupalEntityPage, miss, len(miss))); loc != nil {
		t.Errorf("an unknown entity type leads to %+v", loc)
	}
	if h := s.Hover().GetHover(uri, drupalEntityPage, positionOf(t, drupalEntityPage, "$node = ", 2)); h == nil || !strings.Contains(h.Contents.Value, "Node") {
		t.Errorf("hover on the loaded node = %+v", h)
	}
	var ids []string
	const list = "getListBuilder('"
	for _, item := range s.Completion().GetCompletions(uri, drupalEntityPage, positionOf(t, drupalEntityPage, list, len(list))) {
		ids = append(ids, item.Label)
	}
	if !slices.Equal(ids, []string{"node", "node_type"}) {
		t.Errorf("entity type ids = %v", ids)
	}
	for _, d := range s.Analyze(uri, drupalEntityPage) {
		if d.Code == "unknown-member" {
			t.Errorf("reported %+v", d)
		}
	}
}
