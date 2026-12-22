package session

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// A plugin's own entity: its fields complete in a Criteria its repository
// searches with, and follow an edit and the removal of its definition.
func TestShopwarePluginEntityFields(t *testing.T) {
	root := t.TempDir()
	const definition, finder = "src/ExampleDefinition.php", "src/Finder.php"
	files := map[string]string{
		"composer.json": `{"name": "swag/example", "type": "shopware-platform-plugin", "autoload": {"psr-4": {"Swag\\Example\\": "src/"}}, "extra": {"shopware-plugin-class": "Swag\\Example\\SwagExample"}}`,
		"src/dal.php": `<?php
namespace Shopware\Core\Framework\DataAbstractionLayer {
    abstract class EntityDefinition {}
    /** @template T */
    class EntityRepository { public function search($criteria, $context) {} }
}
namespace Shopware\Core\Framework\DataAbstractionLayer\Field {
    abstract class Field {}
    class StringField extends Field { public function __construct(string $storageName, string $propertyName) {} }
}
namespace Shopware\Core\Framework\DataAbstractionLayer\Search { class Criteria {} class FieldSorting extends Sorting\FieldSorting {} }
namespace Shopware\Core\Framework\DataAbstractionLayer\Search\Sorting { class FieldSorting { public function __construct(string $field) {} } }
`,
		definition: `<?php
namespace Swag\Example;
use Shopware\Core\Framework\DataAbstractionLayer\Field\StringField;
class ExampleCollection {}
class ExampleDefinition extends \Shopware\Core\Framework\DataAbstractionLayer\EntityDefinition {
    public function getEntityName(): string { return 'swag_example'; }
    public function getCollectionClass(): string { return ExampleCollection::class; }
    protected function defineFields() { return [new StringField('headline', 'headline')]; }
}
`,
		finder: `<?php
namespace Swag\Example;
use Shopware\Core\Framework\DataAbstractionLayer\EntityRepository;
use Shopware\Core\Framework\DataAbstractionLayer\Search\Criteria;
use Shopware\Core\Framework\DataAbstractionLayer\Search\Sorting\FieldSorting;
class Finder {
    /** @param EntityRepository<ExampleCollection> $examples */
    public function __construct(private EntityRepository $examples) {}
    public function run($context) {
        $criteria = new Criteria();
        $criteria->addSorting(new FieldSorting('head'));
        return $this->examples->search($criteria, $context);
    }
}
`,
	}
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Open(context.Background(), root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	uri := symbols.PathToURI(filepath.Join(root, finder))
	pos := positionOf(t, files[finder], "'head'", len("'head"))
	offered := func() []string {
		return completionLabels(s.Completion().GetCompletions(uri, files[finder], pos))
	}
	if got := offered(); !slices.Equal(got, []string{"headline"}) {
		t.Fatalf("offered %v, want headline", got)
	}
	defURI := symbols.PathToURI(filepath.Join(root, definition))
	loc := s.Analyzer().FindDefinition(uri, strings.Replace(files[finder], "'head'", "'headline'", 1), pos)
	if loc == nil || loc.URI != defURI || loc.Range.Start.Line != 7 {
		t.Errorf("definition = %+v", loc)
	}

	edited := strings.Replace(files[definition], "'headline')", "'heading')", 1)
	s.ws.IndexFile(defURI, edited)
	s.ws.UpdateFile(defURI, edited)
	if got := offered(); !slices.Equal(got, []string{"heading"}) {
		t.Errorf("after an edit: offered %v, want heading", got)
	}
	s.ws.RemoveFile(defURI)
	if got := offered(); len(got) != 0 {
		t.Errorf("after the definition is gone: offered %v", got)
	}
}
