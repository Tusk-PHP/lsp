package container

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestSymfonyParametersFromServicesYAML(t *testing.T) {
	const yaml = `parameters:
    app.admin_email: 'admin@example.com'
    "app.locales": [en, fr]
    app.nested:
        key: value
    app.port: 8080

services:
    _defaults:
        autowire: true

when@prod:
    parameters:
        app.cdn: https://cdn.example.com
    services:
        App\Mailer: ~
`
	parts := parseSymfonyServicesYAML("/project/config/services.yaml", yaml)
	dev := appliedIn("dev", parts)
	want := map[string]string{"app.admin_email": "admin@example.com", "app.locales": "", "app.nested": "", "app.port": "8080"}
	if len(dev.parameters) != len(want) {
		t.Errorf("dev parameters: got %v", dev.parameters)
	}
	for name, value := range want {
		p, ok := dev.parameters[name]
		if !ok || p.Value != value {
			t.Errorf("%s: got %+v, want value %q", name, p, value)
		}
	}
	if _, ok := dev.parameters["key"]; ok {
		t.Error("a nested mapping's key was read as a parameter")
	}
	if p := dev.parameters["app.port"]; p.DefinitionURI != symbols.PathToURI("/project/config/services.yaml") || p.Definition.Start.Line != 5 || p.Definition.Start.Character != 4 || p.Definition.End.Character != 12 {
		t.Errorf("app.port's definition: got %+v", p)
	}
	prod := appliedIn("prod", parts)
	if p, ok := prod.parameters["app.cdn"]; !ok || p.Value != "https://cdn.example.com" || p.Definition.Start.Line != 13 {
		t.Errorf("when@prod parameter: got %+v", p)
	}
	if _, ok := dev.parameters["app.cdn"]; ok {
		t.Error("a when@prod parameter was defined in dev")
	}
	if prod.bindings[`App\Mailer`] == nil {
		t.Error("the when@prod services were lost")
	}
}

func TestSymfonyParametersFromPHPConfigAndOverride(t *testing.T) {
	root := t.TempDir()
	writeProjectFile(t, root, ".env", "APP_ENV=dev\n")
	writeProjectFile(t, root, "config/services.yaml", "parameters:\n    app.name: From YAML\n    app.only_yaml: yes\n")
	php := writeProjectFile(t, root, "config/services.php", `<?php
use Symfony\Component\DependencyInjection\Loader\Configurator\ContainerConfigurator;
return static function (ContainerConfigurator $container): void {
    $parameters = $container->parameters();
    $parameters->set('app.name', 'From PHP');
    $container->parameters()->set('app.debug', true)->set('app.chained', 3);
    $container->services()->set('app.not_a_parameter', \stdClass::class);
};
`)
	ca := NewContainerAnalyzer(symbols.NewIndex(), root, "symfony")
	if err := ca.Analyze(); err != nil {
		t.Fatal(err)
	}
	if p := ca.Parameter("app.name"); p == nil || p.Value != "From PHP" || p.DefinitionURI != symbols.PathToURI(php) || p.Definition.Start.Line != 4 {
		t.Errorf("services.php overrides services.yaml: got %+v", p)
	}
	if p := ca.Parameter("app.debug"); p == nil || p.Value != "true" {
		t.Errorf("app.debug: got %+v", p)
	}
	if ca.Parameter("app.chained") == nil || ca.Parameter("app.only_yaml") == nil {
		t.Error("a chained set() or a YAML-only parameter is missing")
	}
	if ca.Parameter("app.not_a_parameter") != nil {
		t.Error("a service was read as a parameter")
	}
	var names []string
	for _, p := range ca.Parameters() {
		names = append(names, p.Name)
	}
	if got := len(names); got != 4 || names[0] != "app.chained" || names[3] != "app.only_yaml" {
		t.Errorf("Parameters() = %v, want 4 sorted by name", names)
	}

	writeProjectFile(t, root, "config/services.php", "<?php\nreturn static function ($container) {};\n")
	if err := ca.Update(php); err != nil {
		t.Fatal(err)
	}
	if p := ca.Parameter("app.name"); p == nil || p.Value != "From YAML" {
		t.Errorf("after services.php dropped it, app.name: got %+v", p)
	}
}

func TestSymfonyParametersFollowThePHPConfigsEnvironment(t *testing.T) {
	files := map[string]string{
		"config/services.php": `<?php
namespace Symfony\Component\DependencyInjection\Loader\Configurator;

return App::config([
    'parameters' => ['app.name' => 'Shop', 'app.port' => 8080],
    'when@prod' => ['parameters' => ['app.name' => 'Shop (prod)', 'app.cdn' => 'https://cdn.example.com']],
]);
`,
		"config/packages/cache.php": `<?php
namespace Symfony\Component\DependencyInjection\Loader\Configurator;

return function (ContainerConfigurator $container) {
    $parameters = $container->parameters();
    $parameters->set('app.cache', 'array');
    if ($container->env() === 'prod') {
        $parameters->set('app.cache', 'redis');
        $parameters->set('app.prod_only', true);
    }
};
`,
	}
	for env, want := range map[string]map[string]string{
		"dev":  {"app.name": "Shop", "app.port": "8080", "app.cdn": "", "app.cache": "array", "app.prod_only": ""},
		"prod": {"app.name": "Shop (prod)", "app.port": "8080", "app.cdn": "https://cdn.example.com", "app.cache": "redis", "app.prod_only": "true"},
	} {
		t.Run(env, func(t *testing.T) {
			ca, _ := symfonyProject(t, withEnvironment("APP_ENV="+env+"\n", files))
			for name, value := range want {
				p := ca.Parameter(name)
				switch {
				case value == "" && p != nil:
					t.Errorf("%s is defined in %s: %+v", name, env, p)
				case value != "" && (p == nil || p.Value != value):
					t.Errorf("%s: got %+v, want %q", name, p, value)
				}
			}
		})
	}
}

// config/packages sets parameters too, by environment; config/services.yaml,
// which Symfony loads after it, overrides them.
func TestSymfonyParametersFromPackages(t *testing.T) {
	root := t.TempDir()
	writeProjectFile(t, root, ".env", "APP_ENV=dev\n")
	writeProjectFile(t, root, "config/packages/app.yaml", "parameters:\n    app.supported_locales: [en, fr]\n    app.timeout: 30\n    app.name: From packages\n\nframework:\n    secret: '%env(APP_SECRET)%'\n\nwhen@prod:\n    parameters:\n        app.cdn: https://cdn.example.com\n")
	writeProjectFile(t, root, "config/packages/dev/debug.yaml", "parameters:\n    app.debug_toolbar: true\n")
	writeProjectFile(t, root, "config/packages/prod/cache.yaml", "parameters:\n    app.cache_ttl: 3600\n")
	writeProjectFile(t, root, "config/services.yaml", "parameters:\n    app.name: From services\n")
	ca := NewContainerAnalyzer(symbols.NewIndex(), root, "symfony")
	if err := ca.Analyze(); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"app.supported_locales": "", "app.timeout": "30", "app.debug_toolbar": "true", "app.name": "From services"} {
		if p := ca.Parameter(name); p == nil || p.Value != want {
			t.Errorf("%s = %+v, want value %q", name, p, want)
		}
	}
	for _, name := range []string{"app.cdn", "app.cache_ttl", "framework", "secret"} {
		if p := ca.Parameter(name); p != nil {
			t.Errorf("%s is a parameter in dev: %+v", name, p)
		}
	}
	if p := ca.Parameter("app.timeout"); p.DefinitionURI != symbols.PathToURI(root+"/config/packages/app.yaml") || p.Definition.Start.Line != 2 {
		t.Errorf("app.timeout is defined at %+v, want line 2 of config/packages/app.yaml", p)
	}
}

// A bundle's extension sets parameters with setParameter(): a literal name
// is a parameter, going to the call, with its value when that's a literal.
func TestSymfonyParametersFromBundleExtension(t *testing.T) {
	root := t.TempDir()
	writeProjectFile(t, root, "config/bundles.php", "<?php\nreturn [\n    Acme\\MailBundle\\AcmeMailBundle::class => ['all' => true],\n];\n")
	idx := symbols.NewIndex()
	bundle := "<?php\nnamespace Acme\\MailBundle;\nclass AcmeMailBundle {}\n"
	path := writeProjectFile(t, root, "vendor/acme/mail-bundle/AcmeMailBundle.php", bundle)
	idx.IndexFile(symbols.PathToURI(path), bundle)
	extension := writeProjectFile(t, root, "vendor/acme/mail-bundle/DependencyInjection/AcmeMailExtension.php", `<?php
namespace Acme\MailBundle\DependencyInjection;

class AcmeMailExtension extends Extension
{
    public function load(array $configs, ContainerBuilder $container): void
    {
        $config = $this->processConfiguration(new Configuration(), $configs);
        $container->setParameter('acme_mail.sender', $config['sender']);
        $container->setParameter('acme_mail.retries', 3);
        $container->setParameter($dynamic, 'x');
        $container->setParameter('.acme_mail.build_only', true);
    }
}
`)
	writeProjectFile(t, root, "config/services.yaml", "parameters:\n    acme_mail.retries: 5\n")
	ca := NewContainerAnalyzer(idx, root, "symfony")
	if err := ca.Analyze(); err != nil {
		t.Fatal(err)
	}
	sender := ca.Parameter("acme_mail.sender")
	if sender == nil || sender.Value != "" || sender.DefinitionURI != symbols.PathToURI(extension) || sender.Definition.Start.Line != 8 {
		t.Errorf("acme_mail.sender = %+v, want no value, defined on line 8 of the extension", sender)
	}
	if p := ca.Parameter("acme_mail.retries"); p == nil || p.Value != "5" {
		t.Errorf("acme_mail.retries = %+v, want the app's 5 over the extension's 3", p)
	}
	if n := len(ca.Parameters()); n != 2 {
		t.Errorf("got %d parameters, want 2: %+v", n, ca.Parameters())
	}
}
