package analyzer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/container"
	frameworklaravel "github.com/Tusk-PHP/lsp/internal/framework/laravel"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestDefinitionSymfonyParameter(t *testing.T) {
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
	envURI := write(".env", "APP_ENV=dev\nDATABASE_URL=postgres://db/app\n")
	servicesURI := write("config/services.yaml", "parameters:\n    app.admin_email: admin@example.com\nservices:\n    app.transport:\n        class: App\\Transport\n")
	idx := symbols.NewIndex()
	idx.IndexFile("file:///vendor/bag.php", "<?php\nnamespace Symfony\\Component\\DependencyInjection\\ParameterBag;\ninterface ContainerBagInterface {}\n")
	ca := container.NewContainerAnalyzer(idx, root, "symfony")
	if err := ca.Analyze(); err != nil {
		t.Fatal(err)
	}
	a := NewAnalyzer(idx, ca)
	a.SetEnvKeys(frameworklaravel.NewEnvKeys(root))

	src := `<?php
use Symfony\Component\DependencyInjection\Attribute\Autowire;
use Symfony\Component\DependencyInjection\ParameterBag\ContainerBagInterface;
class Mailer extends \Symfony\Bundle\FrameworkBundle\Controller\AbstractController {
    public function __construct(
        #[Autowire('%app.admin_email%')] string $from,
        #[Autowire(env: 'DATABASE_URL')] string $url,
        #[Autowire('%env(resolve:DATABASE_URL)%')] string $resolved,
        private ContainerBagInterface $params,
        #[Autowire(service: 'app.transport')] object $transport,
        #[Autowire('@app.transport')] object $sameTransport,
        #[Autowire(service: 'app.unknown')] object $unknown,
        #[Autowire('@@app.transport')] string $literal,
    ) {}
    public function send() {
        $this->getParameter('app.admin_email');
        $this->params->get('app.admin_email');
        $this->getParameter('app.unknown');
    }
}
`
	at := func(anchor string) protocol.Position {
		i := strings.Index(src, anchor) + len(anchor) - 2
		return protocol.Position{Line: strings.Count(src[:i], "\n"), Character: i - strings.LastIndex(src[:i], "\n") - 1}
	}
	uri := symbols.PathToURI(filepath.Join(root, "src/Mailer.php"))
	idx.IndexFile(uri, src)
	for anchor, want := range map[string]struct {
		uri  string
		line int
	}{
		"Autowire('%app.admin_email":          {servicesURI, 1},
		"env: 'DATABASE_URL":                  {envURI, 1},
		"resolve:DATABASE_URL":                {envURI, 1},
		"getParameter('app.admin_email":       {servicesURI, 1},
		"$this->params->get('app.admin_email": {servicesURI, 1},
		"service: 'app.transport":             {servicesURI, 3},
		"Autowire('@app.transport":            {servicesURI, 3},
	} {
		if loc := a.FindDefinition(uri, src, at(anchor)); loc == nil || loc.URI != want.uri || loc.Range.Start.Line != want.line {
			t.Errorf("%s: got %+v, want %s line %d", anchor, loc, want.uri, want.line)
		}
	}
	// An undefined parameter or service, and a string escaping its @, go
	// nowhere.
	for _, anchor := range []string{"getParameter('app.unknown", "service: 'app.unknown", "Autowire('@@app.transport"} {
		if loc := a.FindDefinition(uri, src, at(anchor)); loc != nil {
			t.Errorf("%s went to %+v", anchor, loc)
		}
	}
}

func TestFindYAMLDefinition(t *testing.T) {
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
	envURI := write(".env", "MAILER_DSN=smtp://localhost\n")
	src := "parameters:\n    app.admin_email: admin@example.com\nservices:\n    App\\Mailer:\n        arguments: ['%app.admin_email%', '%env(resolve:MAILER_DSN)%', '%kernel.project_dir%']\n"
	servicesURI := write("config/services.yaml", src)
	idx := symbols.NewIndex()
	analyze := func(framework string) *Analyzer {
		ca := container.NewContainerAnalyzer(idx, root, framework)
		if err := ca.Analyze(); err != nil {
			t.Fatal(err)
		}
		a := NewAnalyzer(idx, ca)
		a.SetEnvKeys(frameworklaravel.NewEnvKeys(root))
		return a
	}
	at := func(anchor string) protocol.Position {
		i := strings.Index(src, anchor) + 2
		return protocol.Position{Line: strings.Count(src[:i], "\n"), Character: i - strings.LastIndex(src[:i], "\n") - 1}
	}
	a := analyze("symfony")
	if loc := a.FindYAMLDefinition(servicesURI, src, at("app.admin_email%")); loc == nil || loc.URI != servicesURI || loc.Range.Start.Line != 1 {
		t.Errorf("parameter: got %+v", loc)
	}
	if loc := a.FindYAMLDefinition(servicesURI, src, at("MAILER_DSN)")); loc == nil || loc.URI != envURI {
		t.Errorf("env key: got %+v", loc)
	}
	for _, none := range []string{"kernel.project_dir", "arguments"} {
		if loc := a.FindYAMLDefinition(servicesURI, src, at(none)); loc != nil {
			t.Errorf("%s: got %+v", none, loc)
		}
	}
	if loc := a.FindYAMLDefinition(symbols.PathToURI(filepath.Join(root, "ci.yaml")), src, at("app.admin_email%")); loc != nil {
		t.Errorf("a YAML file outside config/: got %+v", loc)
	}
	if loc := analyze("laravel").FindYAMLDefinition(servicesURI, src, at("app.admin_email%")); loc != nil {
		t.Errorf("outside Symfony: got %+v", loc)
	}
}
