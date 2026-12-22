package lsp

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// An entity type's id goes to its class, and a method of the entity a storage
// loads to its declaration, following the entity class as it is edited.
func TestDrupalEntitiesFollowTheirClass(t *testing.T) {
	t.Parallel()
	const page, pageText = "modules/shop/src/Page.php", "<?php\nnamespace Drupal\\shop;\nclass Page {\n  public function view() { \\Drupal::entityTypeManager()->getStorage('order')->load(1)->total(); }\n}\n"
	const order = "modules/shop/src/Entity/Order.php"
	declaring := func(id string) string {
		return "<?php\nnamespace Drupal\\shop\\Entity;\n#[\\Drupal\\Core\\Entity\\Attribute\\ContentEntityType(id: '" + id + "')]\nclass Order {\n  public function total() {}\n}\n"
	}
	h, root := startWatchedProject(t, map[string]string{
		".tusk-php.json":      `{"framework": "drupal"}`,
		"core/lib/Drupal.php": "<?php\nclass Drupal {\n  /** @return \\Drupal\\Core\\Entity\\EntityTypeManagerInterface */\n  public static function entityTypeManager() {}\n}\n",
		"core/lib/Drupal/Core/Entity/api.php": `<?php
namespace Drupal\Core\Entity\Attribute { class EntityType {} class ContentEntityType extends EntityType {} }
namespace Drupal\Core\Entity {
interface EntityInterface {}
interface EntityTypeManagerInterface { /** @return EntityStorageInterface */ public function getStorage($entity_type_id); }
interface EntityStorageInterface { /** @return EntityInterface|null */ public function load($id); } }
namespace Drupal\Core\Entity\Sql { class SqlContentEntityStorage implements \Drupal\Core\Entity\EntityStorageInterface { /** {@inheritdoc} */ public function load($id) {} } }
`,
		order: declaring("order"),
		page:  pageText,
	}, watchingClient(), nil)
	uri := h.open(filepath.Join(root, page), pageText)
	expect := func(when string, found bool) {
		t.Helper()
		for _, needle := range []string{"'order'", "total"} {
			var locs []testLocation
			ok := false
			for deadline := time.Now().Add(10 * time.Second); !ok && time.Now().Before(deadline); {
				locs = livewireDefinition(t, h, uri, pageText, needle, 2)
				ok = found && len(locs) == 1 && strings.HasSuffix(locs[0].URI, "/Order.php") || !found && len(locs) == 0
				if !ok {
					time.Sleep(20 * time.Millisecond)
				}
			}
			if !ok {
				t.Fatalf("%s: definition of %s = %+v, want one: %v", when, needle, locs, found)
			}
		}
	}
	expect("once indexed", true)
	path := filepath.Join(root, order)
	orderURI := h.open(path, declaring("order"))
	change := func(id string, version int) {
		h.notify("textDocument/didChange", map[string]interface{}{
			"textDocument":   map[string]interface{}{"uri": orderURI, "version": version},
			"contentChanges": []map[string]interface{}{{"text": declaring(id)}},
		})
	}
	change("renamed", 2)
	expect("after the id changed", false)
	change("order", 3)
	expect("after it changed back", true)
}
