package container

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/framework/drupal"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

const drupalEntityAPI = `<?php
namespace Drupal\Component\Plugin\Attribute { interface AttributeInterface {} }
namespace Drupal\Core\Entity\Attribute { class EntityType implements \Drupal\Component\Plugin\Attribute\AttributeInterface {} class ContentEntityType extends EntityType {} }
namespace Drupal\Core\Entity {
interface EntityTypeManagerInterface { /** @return EntityStorageInterface */ public function getStorage($entity_type_id); }
class EntityTypeManager implements EntityTypeManagerInterface { /** {@inheritdoc} */ public function getStorage($entity_type_id) {} }
interface EntityStorageInterface {} }
namespace Drupal\node { class NodeStorage implements \Drupal\Core\Entity\EntityStorageInterface {} }
namespace Drupal\node\Entity {
#[\Drupal\Core\Entity\Attribute\ContentEntityType(id: 'node', handlers: ['storage' => \Drupal\node\NodeStorage::class])]
class Node {} }
`

// getStorage() on the entity type manager, a service, gives the storage of
// the entity type its id names. A decorated manager, as with the Trash module,
// is still one, though which class it is isn't known, and another decorated
// service stays untyped.
func TestDrupalEntityStorage(t *testing.T) {
	const (
		manager  = `Drupal\Core\Entity\EntityTypeManager`
		contract = `Drupal\Core\Entity\EntityTypeManagerInterface`
		storage  = `Drupal\node\NodeStorage<Drupal\node\Entity\Node>`
	)
	for name, c := range map[string]struct{ services, manager string }{
		"plain":     {"services: {}\n", manager},
		"decorated": {"services:\n  Drupal\\trash\\TrashManager:\n    decorates: entity_type.manager\n  trash.user:\n    class: Drupal\\trash\\User\n    decorates: current_user\n", contract},
	} {
		t.Run(name, func(t *testing.T) {
			root, idx := drupalSite(t)
			writeProjectFile(t, root, "web/modules/trash/trash.info.yml", "name: Trash\ntype: module\n")
			writeProjectFile(t, root, "web/modules/trash/trash.services.yml", c.services)
			idx.IndexFile("file:///entities.php", drupalEntityAPI)
			ca := NewContainerAnalyzer(idx, root, "drupal")
			if err := ca.Analyze(); err != nil {
				t.Fatal(err)
			}
			typeOf := func(code string) string {
				file := parser.ParseFile("<?php\n"+code+";\n", token.Latest)
				return NewEngine(idx, ca).Resolver().NodeType(file, file.Tree.Stmts[len(file.Tree.Stmts)-1].(*ast.ExprStmt).Expr).FullString()
			}
			const service = `\Drupal::service('entity_type.manager')`
			if got := typeOf(service + "->getStorage('node')"); got != `Drupal\Core\Entity\EntityStorageInterface` {
				t.Errorf("before the plugins are known, the storage is %q", got)
			}
			ca.SetDrupalPlugins(drupal.DiscoverPlugins(idx))
			user := `Drupal\Core\Session\AccountProxy`
			if name == "decorated" {
				user = ""
			}
			for code, want := range map[string]string{
				service:                            c.manager,
				service + "->getStorage('node')":   storage,
				service + "->getStorage('other')":  `Drupal\Core\Entity\EntityStorageInterface`,
				`\Drupal::service('current_user')`: user,
			} {
				if got := typeOf(code); got != want {
					t.Errorf("%s = %q, want %q", code, got, want)
				}
			}
		})
	}
}
