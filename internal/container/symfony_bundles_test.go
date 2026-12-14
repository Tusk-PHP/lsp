package container

import (
	"path/filepath"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// symfonyAppWithBundles writes an app whose config/bundles.php enables a
// vendor bundle in every environment, a src/-style bundle only in dev, and
// a bundle that isn't installed; and indexes their classes.
func symfonyAppWithBundles(t *testing.T) (string, *symbols.Index) {
	t.Helper()
	root := t.TempDir()
	writeProjectFile(t, root, "config/bundles.php", `<?php
return [
    Acme\MailBundle\AcmeMailBundle::class => ['all' => true],
    Acme\Debug\AcmeDebugBundle::class => ['dev' => true, 'test' => false],
    Acme\Missing\MissingBundle::class => ['all' => true],
    'Acme\Off\OffBundle' => ['prod' => false],
    Acme\Unsaved\UnsavedBundle::class => ['all' => true],
];
`)
	idx := symbols.NewIndex()
	for rel, src := range map[string]string{
		"vendor/acme/mail-bundle/AcmeMailBundle.php":       "<?php\nnamespace Acme\\MailBundle;\nclass AcmeMailBundle {}\n",
		"vendor/acme/debug-bundle/src/AcmeDebugBundle.php": "<?php\nnamespace Acme\\Debug;\nclass AcmeDebugBundle {}\n",
	} {
		path := writeProjectFile(t, root, rel, src)
		idx.IndexFile(symbols.PathToURI(path), src)
	}
	// A bundle class only open in the editor has no folder.
	idx.IndexFile("untitled:Untitled-1", "<?php\nnamespace Acme\\Unsaved;\nclass UnsavedBundle {}\n")
	writeProjectFile(t, root, "vendor/acme/mail-bundle/Resources/config/services.php", `<?php
return static function ($container) {
    $container->services()
        ->set('acme.mailer', 'Acme\MailBundle\Mailer')
        ->set('acme.transport', 'Acme\MailBundle\SmtpTransport')
        ->alias('Acme\MailBundle\MailerInterface', 'acme.mailer');
};
`)
	writeProjectFile(t, root, "vendor/acme/mail-bundle/Resources/config/nested/queue.yaml", "services:\n    acme.queue:\n        class: Acme\\MailBundle\\Queue\n")
	writeProjectFile(t, root, "vendor/acme/mail-bundle/Resources/config/schema.xsd", "<xsd/>")
	writeProjectFile(t, root, "vendor/acme/debug-bundle/config/services.php", `<?php
return static function ($container) {
    $container->services()->set('acme.dumper', 'Acme\Debug\Dumper');
};
`)
	// The app overrides one of the bundle's services.
	writeProjectFile(t, root, "config/services.yaml", "services:\n    acme.transport:\n        class: App\\Mail\\NullTransport\n")
	return root, idx
}

func TestSymfonyBundlesRegisterServices(t *testing.T) {
	root, idx := symfonyAppWithBundles(t)
	writeProjectFile(t, root, ".env", "APP_ENV=prod\n")
	ca := NewContainerAnalyzer(idx, root, "symfony")
	if err := ca.Analyze(); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{
		"acme.mailer":                     `Acme\MailBundle\Mailer`,
		`Acme\MailBundle\MailerInterface`: `Acme\MailBundle\Mailer`,
		"acme.queue":                      `Acme\MailBundle\Queue`,
		"acme.transport":                  `App\Mail\NullTransport`,
		"acme.dumper":                     "", // a dev bundle in prod
	} {
		if got := concreteOf(ca, id); got != want {
			t.Errorf("%s = %q, want %q", id, got, want)
		}
	}
	mailer := ca.LookupBinding("acme.mailer")
	if want := symbols.PathToURI(filepath.Join(root, "vendor/acme/mail-bundle/Resources/config/services.php")); mailer.DefinitionURI != want || mailer.Definition.Start.Line != 3 {
		t.Errorf("acme.mailer is defined at %s line %d, want the bundle's services.php line 3", mailer.DefinitionURI, mailer.Definition.Start.Line)
	}
	if got := ca.LookupBinding("acme.transport").DefinitionURI; got != symbols.PathToURI(filepath.Join(root, "config/services.yaml")) {
		t.Errorf("the overridden acme.transport is defined in %s, want the app's services.yaml", got)
	}
}

func TestSymfonyBundlesFollowTheirEnvironments(t *testing.T) {
	root, idx := symfonyAppWithBundles(t)
	writeProjectFile(t, root, ".env", "APP_ENV=dev\n")
	ca := NewContainerAnalyzer(idx, root, "symfony")
	if err := ca.Analyze(); err != nil {
		t.Fatal(err)
	}
	if got := concreteOf(ca, "acme.dumper"); got != `Acme\Debug\Dumper` {
		t.Errorf("acme.dumper in dev = %q, want the src/-style bundle's config/ service", got)
	}

	// bundles.php drops the debug bundle: its services go.
	bundles := writeProjectFile(t, root, "config/bundles.php", "<?php\nreturn [\n    Acme\\MailBundle\\AcmeMailBundle::class => ['all' => true],\n];\n")
	if err := ca.Update(bundles); err != nil {
		t.Fatal(err)
	}
	if got := concreteOf(ca, "acme.dumper"); got != "" {
		t.Errorf("acme.dumper = %q after its bundle was removed", got)
	}
	// A bundle's file saved is read again on its own.
	services := writeProjectFile(t, root, "vendor/acme/mail-bundle/Resources/config/services.php", "<?php\nreturn static function ($container) {\n    $container->services()->set('acme.mailer', 'Acme\\MailBundle\\FastMailer');\n};\n")
	if err := ca.Update(services); err != nil {
		t.Fatal(err)
	}
	if got := concreteOf(ca, "acme.mailer"); got != `Acme\MailBundle\FastMailer` {
		t.Errorf("acme.mailer after its file changed = %q", got)
	}
	if err := ca.Update(filepath.Join(root, "vendor/acme/mail-bundle/Resources/config/schema.xsd")); err != nil {
		t.Fatal(err)
	}
}

// Outside Symfony, bundles.php means nothing.
func TestBundlesAreSymfonyOnly(t *testing.T) {
	root, idx := symfonyAppWithBundles(t)
	ca := NewContainerAnalyzer(idx, root, "laravel")
	if err := ca.Analyze(); err != nil {
		t.Fatal(err)
	}
	if got := concreteOf(ca, "acme.mailer"); got != "" || ca.isBundlesFile(filepath.Join(root, "config/bundles.php")) {
		t.Errorf("a Laravel project read a bundle: %q", got)
	}
	if _, ok := (&ContainerAnalyzer{}).bundleOf(root); ok {
		t.Error("an analyzer that never analyzed has bundles")
	}
}
