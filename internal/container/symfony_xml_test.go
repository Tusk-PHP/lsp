package container

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// A bundle configured in XML: services, an alias, a parent, tags, a
// prototype, an environment's services, a file it imports, and another XML
// file that isn't a container; and the app's YAML overriding one of them.
func TestSymfonyBundleXMLRegistersServices(t *testing.T) {
	root := t.TempDir()
	writeProjectFile(t, root, "config/bundles.php", "<?php\nreturn [\n    Acme\\MailBundle\\AcmeMailBundle::class => ['all' => true],\n];\n")
	idx := symbols.NewIndex()
	for rel, src := range map[string]string{
		"vendor/acme/mail-bundle/AcmeMailBundle.php":       "<?php\nnamespace Acme\\MailBundle;\nclass AcmeMailBundle {}\n",
		"vendor/acme/mail-bundle/Handler/SendHandler.php":  "<?php\nnamespace Acme\\MailBundle\\Handler;\nclass SendHandler {}\n",
		"vendor/acme/mail-bundle/Handler/BaseHandler.php":  "<?php\nnamespace Acme\\MailBundle\\Handler;\nabstract class BaseHandler {}\n",
		"vendor/acme/mail-bundle/Handler/HandlerFace.php":  "<?php\nnamespace Acme\\MailBundle\\Handler;\ninterface HandlerFace {}\n",
		"vendor/acme/mail-bundle/Transport/SmtpSender.php": "<?php\nnamespace Acme\\MailBundle\\Transport;\nclass SmtpSender {}\n",
	} {
		path := writeProjectFile(t, root, rel, src)
		idx.IndexFile(symbols.PathToURI(path), src)
	}
	writeProjectFile(t, root, "vendor/acme/mail-bundle/Resources/config/services.xml", `<?xml version="1.0" encoding="UTF-8" ?>
<container xmlns="http://symfony.com/schema/dic/services">
    <imports>
        <import resource="services/transport.xml"/>
    </imports>
    <parameters>
        <parameter key="acme.mail.from">noreply@example.com</parameter>
    </parameters>
    <services>
        <defaults autowire="true" public="false"/>
        <prototype namespace="Acme\MailBundle\Handler\" resource="../../Handler/*"/>
        <service id="acme.mailer" class="Acme\MailBundle\Mailer" shared="false">
            <argument type="service" id="acme.transport"/>
            <tag name="monolog.logger" channel="mail"/>
        </service>
        <service id="Acme\MailBundle\MailerInterface" alias="acme.mailer"/>
        <service id="acme.bulk_mailer" parent="acme.mailer"/>
        <service id="acme.transport" class="Acme\MailBundle\SmtpTransport"/>
    </services>
    <when env="dev">
        <services>
            <service id="acme.dumper" class="Acme\MailBundle\Dumper"/>
        </services>
    </when>
</container>
`)
	writeProjectFile(t, root, "vendor/acme/mail-bundle/Resources/config/services/transport.xml", `<container><services><service id="acme.smtp" class="Acme\MailBundle\Transport\SmtpSender"/></services></container>`)
	writeProjectFile(t, root, "vendor/acme/mail-bundle/Resources/config/doctrine/Message.orm.xml", `<doctrine-mapping><entity name="Acme\MailBundle\Message"><id name="id"/></entity></doctrine-mapping>`)
	// The app overrides the bundle's transport.
	writeProjectFile(t, root, "config/services.yaml", "services:\n    acme.transport:\n        class: App\\Mail\\NullTransport\n")
	writeProjectFile(t, root, ".env", "APP_ENV=prod\n")

	ca := NewContainerAnalyzer(idx, root, "symfony")
	if err := ca.Analyze(); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{
		"acme.mailer":                          `Acme\MailBundle\Mailer`,
		`Acme\MailBundle\MailerInterface`:      `Acme\MailBundle\Mailer`,
		"acme.smtp":                            `Acme\MailBundle\Transport\SmtpSender`,
		`Acme\MailBundle\Handler\SendHandler`:  `Acme\MailBundle\Handler\SendHandler`,
		`Acme\MailBundle\Handler\BaseHandler`:  "", // abstract
		`Acme\MailBundle\Handler\HandlerFace`:  "", // an interface
		`Acme\MailBundle\Transport\SmtpSender`: "", // outside the prototype's resource
		"acme.transport":                       `App\Mail\NullTransport`,
		"acme.dumper":                          "", // dev only
		"id":                                   "", // the Doctrine mapping isn't read
	} {
		if got := concreteOf(ca, id); got != want {
			t.Errorf("%s = %q, want %q", id, got, want)
		}
	}
	mailer := ca.LookupBinding("acme.mailer")
	if want := symbols.PathToURI(filepath.Join(root, "vendor/acme/mail-bundle/Resources/config/services.xml")); mailer.DefinitionURI != want || mailer.Definition.Start.Line != 11 {
		t.Errorf("acme.mailer is defined at %s line %d, want services.xml line 11", mailer.DefinitionURI, mailer.Definition.Start.Line)
	}
	if mailer.Singleton || !slices.Contains(mailer.Tags, "monolog.logger") {
		t.Errorf("acme.mailer: singleton %v, tags %v; want shared=false and its tag", mailer.Singleton, mailer.Tags)
	}
	if got := ca.LookupBinding("acme.transport").DefinitionURI; got != symbols.PathToURI(filepath.Join(root, "config/services.yaml")) {
		t.Errorf("the overridden acme.transport is defined in %s, want the app's services.yaml", got)
	}
}

// The app's own config/services.xml and the files under config/services/.
func TestSymfonyAppServicesXML(t *testing.T) {
	root := t.TempDir()
	writeProjectFile(t, root, "config/services.xml", `<container><services><service id="app.clock" class="App\Clock"/></services></container>`)
	writeProjectFile(t, root, "config/services/mail.xml", `<container><services><service id="app.mailer" class="App\Mailer"/></services></container>`)
	writeProjectFile(t, root, "config/services_test.xml", `<container><services><service id="app.clock" class="App\FrozenClock"/></services></container>`)
	writeProjectFile(t, root, "config/routes.xml", `<routes><route id="app.home" path="/"/></routes>`)
	writeProjectFile(t, root, ".env", "APP_ENV=test\n")
	ca := NewContainerAnalyzer(symbols.NewIndex(), root, "symfony")
	if err := ca.Analyze(); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"app.clock": `App\FrozenClock`, "app.mailer": `App\Mailer`, "app.home": ""} {
		if got := concreteOf(ca, id); got != want {
			t.Errorf("%s = %q, want %q", id, got, want)
		}
	}
}
