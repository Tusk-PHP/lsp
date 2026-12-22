package workspace

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/config"
	"github.com/Tusk-PHP/lsp/internal/container"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// In a Drupal project a storage gives its entity type's class, and follows
// the class as it is edited and removed; Laravel's own mappings stay.
func TestDrupalStorageFollowsTheWorkspace(t *testing.T) {
	root := t.TempDir()
	const order = "modules/shop/src/Entity/Order.php"
	declaring := func(id string) string {
		return "<?php\nnamespace Drupal\\shop\\Entity;\n#[\\Drupal\\Core\\Entity\\Attribute\\ContentEntityType(id: '" + id + "')]\nclass Order {}\n"
	}
	writeFiles(t, root, map[string]string{
		"core/lib/Drupal.php": "<?php\nclass Drupal {\n  /** @return \\Drupal\\Core\\Entity\\EntityTypeManagerInterface */\n  public static function entityTypeManager() {}\n}\n",
		"core/lib/Drupal/Core/Entity/api.php": `<?php
namespace Drupal\Core\Entity\Attribute { class EntityType {} class ContentEntityType extends EntityType {} }
namespace Drupal\Core\Entity {
interface EntityTypeManagerInterface { /** @return EntityStorageInterface */ public function getStorage($entity_type_id); }
interface EntityInterface {}
interface EntityStorageInterface { /** @return EntityInterface|null */ public function load($id); } }
namespace Drupal\Core\Entity\Sql { class SqlContentEntityStorage implements \Drupal\Core\Entity\EntityStorageInterface { /** {@inheritdoc} */ public function load($id) {} } }
`,
		order: declaring("shop_order"),
	})
	cfg := config.DefaultConfig()
	cfg.DatabaseEnabled = boolPtr(false)
	ws, err := Build(context.Background(), Options{RootPath: root, Framework: "drupal", Config: cfg, BuiltinProfile: symbols.DefaultBuiltinProfile()})
	if err != nil {
		t.Fatal(err)
	}
	file := parser.ParseFile("<?php\n\\Drupal::entityTypeManager()->getStorage('shop_order')->load(1);\n", token.Latest)
	expect := func(when, want string) {
		t.Helper()
		got := container.NewEngine(ws.Index, ws.Container).Resolver().NodeType(file, file.Tree.Stmts[len(file.Tree.Stmts)-1].(*ast.ExprStmt).Expr).FullString()
		if strings.TrimPrefix(got, "?") != want {
			t.Errorf("%s, load() gives %q, want %q", when, got, want)
		}
	}
	const entity, declared = `Drupal\shop\Entity\Order`, `Drupal\Core\Entity\EntityInterface`
	expect("after the build", entity)
	uri := symbols.PathToURI(filepath.Join(root, filepath.FromSlash(order)))
	ws.IndexFile(uri, declaring("shop_renamed"))
	expect("after its id changed", declared)
	ws.IndexFile(uri, declaring("shop_order"))
	expect("once it is back", entity)
	ws.RemoveFile(uri)
	expect("after its file was removed", declared)
	if _, ok := ws.Index.TemplateMappingOf(`Illuminate\Support\Collection`); !ok {
		t.Error("a Drupal project lost the mappings of Laravel's collections")
	}
}
