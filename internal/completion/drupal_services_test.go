package completion

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/container"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// Drupal's service ids complete in \Drupal::service(), $container->get() and
// an `@…` argument of a services file.
func TestDrupalServiceIDCompletion(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) string {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return symbols.PathToURI(path)
	}
	write("web/core/lib/Drupal.php", "<?php\nclass Drupal {}\n")
	write("web/core/core.services.yml", "services:\n  entity_type.manager:\n    class: Drupal\\Core\\Entity\\EntityTypeManager\n  entity.repository:\n    class: Drupal\\Core\\Entity\\EntityRepository\n")
	write("web/modules/custom/greeting/greeting.info.yml", "name: Greeting\ntype: module\ncore_version_requirement: ^11\n")
	yamlSrc := "services:\n  greeting.greeter:\n    class: Drupal\\greeting\\Greeter\n    arguments: ['@entity', '@Drupal\\Core']\n  Drupal\\Core\\Entity\\EntityRepositoryInterface: '@entity.repository'\n"
	yamlURI := write("web/modules/custom/greeting/greeting.services.yml", yamlSrc)
	idx := symbols.NewIndex()
	ca := container.NewContainerAnalyzer(idx, root, "drupal")
	if err := ca.Analyze(); err != nil {
		t.Fatal(err)
	}
	p := NewProvider(idx, ca, "drupal")

	src := `<?php
namespace Drupal\greeting;
class Greeter {
    public static function create($container) {
        \Drupal::service('entity');
        $container->get('greeting.');
    }
}
`
	uri := write("web/modules/custom/greeting/src/Greeter.php", src)
	idx.IndexFile(uri, src)
	pos := func(src, anchor string) protocol.Position {
		i := strings.Index(src, anchor) + len(anchor)
		return protocol.Position{Line: strings.Count(src[:i], "\n"), Character: i - strings.LastIndex(src[:i], "\n") - 1}
	}
	labels := func(items []protocol.CompletionItem) []string {
		var out []string
		for _, it := range items {
			out = append(out, it.Label)
		}
		return out
	}
	if got := labels(p.GetCompletions(uri, src, pos(src, "service('entity"))); !slices.Contains(got, "entity_type.manager") || !slices.Contains(got, "entity.repository") {
		t.Errorf(`\Drupal::service(): got %v`, got)
	}
	if got := labels(p.GetCompletions(uri, src, pos(src, "get('greeting."))); !slices.Contains(got, "greeting.greeter") {
		t.Errorf("$container->get(): got %v", got)
	}
	items := p.GetYAMLCompletions(yamlURI, yamlSrc, pos(yamlSrc, "'@entity"))
	var got []string
	for _, it := range items {
		got = append(got, it.Label+"="+it.TextEdit.NewText)
	}
	slices.Sort(got)
	if strings.Join(got, " ") != "entity.repository=entity.repository entity_type.manager=entity_type.manager" {
		t.Errorf("@ argument: got %v", got)
	}
	// A class-named id sorts after the dotted ones.
	classItems := p.GetYAMLCompletions(yamlURI, yamlSrc, pos(yamlSrc, "'@Drupal\\Core"))
	if len(classItems) != 1 || classItems[0].Label != `Drupal\Core\Entity\EntityRepositoryInterface` || classItems[0].SortText[0] != '1' || classItems[0].Detail != `-> Drupal\Core\Entity\EntityRepository` {
		t.Errorf("class-named id: got %+v", classItems)
	}
	// Without a container there is nothing to offer.
	if got := NewProvider(idx, nil, "drupal").GetYAMLCompletions(yamlURI, yamlSrc, pos(yamlSrc, "'@entity")); got != nil {
		t.Errorf("no container: got %v", labels(got))
	}
	if got := p.GetYAMLCompletions(symbols.PathToURI(filepath.Join(root, "web/core/.ddev.yml")), yamlSrc, pos(yamlSrc, "'@entity")); got != nil {
		t.Errorf("a YAML file that isn't a services file: got %v", labels(got))
	}
}
