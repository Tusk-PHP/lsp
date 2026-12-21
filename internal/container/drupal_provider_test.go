package container

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// Which services a service provider changes, and which it can't tell.
func TestParseDrupalProvider(t *testing.T) {
	ca := NewContainerAnalyzer(symbols.NewIndex(), t.TempDir(), "drupal")
	altered := func(src string) []string {
		parts := ca.parseDrupalProvider("/site/web/modules/m/src/MServiceProvider.php", "<?php\nclass MServiceProvider {\n    public function alter($container) {\n"+src+"\n    }\n}\n")
		var ids []string
		for _, p := range parts {
			ids = append(ids, p.contribution.(alteredServices)...)
		}
		slices.Sort(ids)
		return ids
	}
	for name, tt := range map[string]struct {
		src  string
		want []string
	}{
		"chained, past other calls": {`$container->getDefinition('a')->addArgument('x')->setClass('A');`, []string{"a"}},
		"findDefinition":            {`$container->findDefinition('b')->setFactory(['F', 'make']);`, []string{"b"}},
		"through a variable":        {"$d = $container->getDefinition('c');\n$d->setClass('C');", []string{"c"}},
		"a variable with two":       {"$d = $container->getDefinition('c1');\n$d = $container->getDefinition('c2');\n$d->setSynthetic(true);", []string{"c1", "c2"}},
		"register and alias by id":  {"$container->register('d', 'D');\n$container->setAlias('e', 'd');\n$container->setDefinition('f', $def);", []string{"d", "e", "f"}},
		"decorated by a definition": {`$container->register('g.decorator', 'G')->setDecoratedService('g');`, []string{"g", "g.decorator"}},
		"only arguments added":      {`$container->getDefinition('h')->addArgument('x');`, nil},
		"an id not a literal":       {"$container->getDefinition($id)->setClass('I');\n$container->register($id);", nil},
		"no id at all":              {"$container->getDefinition()->setClass('J');\n$container->register();", nil},
		"not a definition":          {"(new Definition())->setClass('K');\n$unknown->setClass('L');", nil},
	} {
		if got := altered(tt.src); !slices.Equal(got, tt.want) {
			t.Errorf("%s: altered %v, want %v", name, got, tt.want)
		}
	}
}

// A changed hook file or service provider is read again; a hook file with no
// class registers nothing, and an alias to a service nothing defines is left
// alone.
func TestDrupalUpdateHooksAndProviders(t *testing.T) {
	root, idx := drupalSite(t)
	ca := NewContainerAnalyzer(idx, root, "drupal")
	if err := ca.Analyze(); err != nil {
		t.Fatal(err)
	}
	hook := filepath.Join(root, "web/modules/custom/greeting/src/Hook/GreetingHooks.php")
	writeProjectFile(t, root, "web/modules/custom/greeting/src/Hook/GreetingHooks.php", "<?php\nnamespace Drupal\\greeting\\Hook;\nfunction helper() {}\n")
	if err := ca.Update(hook); err != nil {
		t.Fatal(err)
	}
	if got := concreteOf(ca, `Drupal\greeting\Hook\GreetingHooks`); got != "" {
		t.Errorf("the hook class removed from its file is still a service: %q", got)
	}
	writeProjectFile(t, root, "web/modules/custom/greeting/src/Hook/GreetingHooks.php", "<?php\nnamespace Drupal\\greeting\\Hook;\nclass FarewellHooks {}\n")
	if err := ca.Update(hook); err != nil {
		t.Fatal(err)
	}
	if got := concreteOf(ca, `Drupal\greeting\Hook\FarewellHooks`); got != `Drupal\greeting\Hook\FarewellHooks` {
		t.Errorf("a hook class added = %q", got)
	}

	provider := writeProjectFile(t, root, "web/modules/custom/greeting/src/GreetingServiceProvider.php", "<?php\nnamespace Drupal\\greeting;\nclass GreetingServiceProvider {\n    public function alter($container) {\n        $container->getDefinition('greeting.greeter')->setClass('Drupal\\greeting\\LoudGreeter');\n    }\n}\n")
	writeProjectFile(t, root, "web/modules/custom/greeting/greeting.services.yml", "services:\n  greeting.greeter:\n    class: Drupal\\greeting\\Greeter\n  greeting.dangling: '@nothing.defines.this'\n  Drupal\\greeting\\GreeterInterface: '@greeting.greeter'\n")
	if err := ca.Update(provider, filepath.Join(root, "web/modules/custom/greeting/greeting.services.yml")); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{
		"greeting.greeter":                 "",
		`Drupal\greeting\GreeterInterface`: `Drupal\greeting\GreeterInterface`,
		"greeting.dangling":                "nothing.defines.this",
	} {
		if got := concreteOf(ca, id); got != want {
			t.Errorf("%s = %q, want %q", id, got, want)
		}
	}
}

func TestIsConfigYAML(t *testing.T) {
	for _, tt := range []struct {
		framework, uri string
		want           bool
	}{
		{"symfony", "file:///app/config/services.yaml", true},
		{"shopware", "file:///app/config/services.yaml", true},
		{"symfony", "file:///app/greeting.services.yml", false},
		{"drupal", "file:///site/web/modules/greeting/greeting.services.yml", true},
		{"drupal", "file:///site/web/modules/greeting/config/install/x.yml", false},
		{"laravel", "file:///app/config/services.yaml", false},
	} {
		if got := IsConfigYAML(tt.framework, tt.uri); got != tt.want {
			t.Errorf("IsConfigYAML(%s, %s) = %v", tt.framework, tt.uri, got)
		}
	}
}
