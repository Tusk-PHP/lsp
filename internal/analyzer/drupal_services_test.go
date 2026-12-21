package analyzer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/container"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// A custom module's service id goes to its registration in the module's
// services file, from \Drupal::service(), $container->get() and an `@…`
// argument in another services file.
func TestDefinitionDrupalServiceID(t *testing.T) {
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
	write("web/core/core.services.yml", "services:\n  current_user:\n    class: Drupal\\Core\\Session\\AccountProxy\n")
	write("web/modules/custom/greeting/greeting.info.yml", "name: Greeting\ntype: module\ncore_version_requirement: ^11\n")
	servicesURI := write("web/modules/custom/greeting/greeting.services.yml", "services:\n  greeting.greeter:\n    class: Drupal\\greeting\\Greeter\n")
	write("web/modules/custom/shout/shout.info.yml", "name: Shout\ntype: module\ncore_version_requirement: ^11\n")
	yamlSrc := "services:\n  shout.shouter:\n    class: Drupal\\shout\\Shouter\n    arguments: ['@greeting.greeter', '@?current_user', '@@literal', '@missing.service']\n"
	yamlURI := write("web/modules/custom/shout/shout.services.yml", yamlSrc)

	idx := symbols.NewIndex()
	idx.IndexFile("file:///Container.php", "<?php\nnamespace Symfony\\Component\\DependencyInjection;\ninterface ContainerInterface {\n    public function get(string $id): ?object;\n}\n")
	ca := container.NewContainerAnalyzer(idx, root, "drupal")
	if err := ca.Analyze(); err != nil {
		t.Fatal(err)
	}
	a := NewAnalyzer(idx, ca)

	src := `<?php
namespace Drupal\shout;
use Symfony\Component\DependencyInjection\ContainerInterface;
class Shouter {
    public static function create(ContainerInterface $container) {
        $container->get('greeting.greeter');
        \Drupal::service('greeting.greeter');
        \Drupal::service('unknown.service');
    }
}
`
	uri := write("web/modules/custom/shout/src/Shouter.php", src)
	idx.IndexFile(uri, src)
	at := func(src, anchor string) protocol.Position {
		i := strings.Index(src, anchor) + len(anchor) - 2
		return protocol.Position{Line: strings.Count(src[:i], "\n"), Character: i - strings.LastIndex(src[:i], "\n") - 1}
	}
	for _, anchor := range []string{"$container->get('greeting.greeter", "\\Drupal::service('greeting.greeter"} {
		if loc := a.FindDefinition(uri, src, at(src, anchor)); loc == nil || loc.URI != servicesURI || loc.Range.Start.Line != 1 {
			t.Errorf("%s: got %+v, want %s line 1", anchor, loc, servicesURI)
		}
	}
	if loc := a.FindDefinition(uri, src, at(src, "unknown.service")); loc != nil {
		t.Errorf("an unknown service went to %+v", loc)
	}
	if loc := a.FindYAMLDefinition(yamlURI, yamlSrc, at(yamlSrc, "@greeting.gr")); loc == nil || loc.URI != servicesURI || loc.Range.Start.Line != 1 {
		t.Errorf("@greeting.greeter: got %+v", loc)
	}
	if loc := a.FindYAMLDefinition(yamlURI, yamlSrc, at(yamlSrc, "@?current_us")); loc == nil || !strings.HasSuffix(loc.URI, "core.services.yml") {
		t.Errorf("@?current_user: got %+v", loc)
	}
	for _, none := range []string{"@@liter", "Drupal\\shou", "@missing.serv"} {
		if loc := a.FindYAMLDefinition(yamlURI, yamlSrc, at(yamlSrc, none)); loc != nil {
			t.Errorf("%s: got %+v", none, loc)
		}
	}
}

// An `@…` argument in a Symfony services file goes to the service too.
func TestFindYAMLDefinitionSymfonyService(t *testing.T) {
	root := t.TempDir()
	src := "services:\n    app.transport:\n        class: App\\Transport\n    App\\Mailer:\n        arguments: ['@app.transport']\n"
	path := filepath.Join(root, "config", "services.yaml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	idx := symbols.NewIndex()
	ca := container.NewContainerAnalyzer(idx, root, "symfony")
	if err := ca.Analyze(); err != nil {
		t.Fatal(err)
	}
	uri := symbols.PathToURI(path)
	i := strings.Index(src, "@app.tr") + 4
	pos := protocol.Position{Line: strings.Count(src[:i], "\n"), Character: i - strings.LastIndex(src[:i], "\n") - 1}
	if loc := NewAnalyzer(idx, ca).FindYAMLDefinition(uri, src, pos); loc == nil || loc.URI != uri || loc.Range.Start.Line != 1 {
		t.Errorf("got %+v, want %s line 1", loc, uri)
	}
}
