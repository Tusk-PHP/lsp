package completion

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

func TestSymfonyParameterCompletion(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(".env", "APP_ENV=dev\nDATABASE_URL=postgres://secret@db/app\n")
	write("config/services.yaml", "parameters:\n    app.admin_email: admin@example.com\n    app.port: 8080\n")
	idx := symbols.NewIndex()
	ca := container.NewContainerAnalyzer(idx, root, "symfony")
	if err := ca.Analyze(); err != nil {
		t.Fatal(err)
	}
	p := NewProvider(idx, ca, "symfony")
	p.SetEnvKeys(frameworklaravel.NewEnvKeys(root))

	src := `<?php
use Symfony\Component\DependencyInjection\Attribute\Autowire;
class Controller extends \Symfony\Bundle\FrameworkBundle\Controller\AbstractController {
    public function __construct(
        #[Autowire('%kernel.pro')] string $dir,
        #[Autowire(env: 'DATA')] string $url,
        #[Autowire('%env(int:APP_')] int $env,
    ) {}
    public function index() {
        $this->getParameter('app.');
    }
    public function query(\Doctrine\ORM\QueryBuilder $qb) {
        $qb->getParameter('app.');
    }
}
`
	uri := symbols.PathToURI(filepath.Join(root, "src/Controller.php"))
	idx.IndexFile(uri, src)
	complete := func(anchor string) []protocol.CompletionItem {
		i := strings.Index(src, anchor) + len(anchor)
		pos := protocol.Position{Line: strings.Count(src[:i], "\n"), Character: i - strings.LastIndex(src[:i], "\n") - 1}
		return p.GetCompletions(uri, src, pos)
	}
	describe := func(items []protocol.CompletionItem) string {
		var out []string
		for _, it := range items {
			edit := ""
			if it.TextEdit != nil {
				edit = it.TextEdit.NewText
			}
			out = append(out, it.Label+"="+edit+"("+it.Detail+")")
		}
		return strings.Join(out, " ")
	}
	if got := describe(complete("getParameter('app.")); got != "app.admin_email=app.admin_email(admin@example.com) app.port=app.port(8080)" {
		t.Errorf("getParameter: got %s", got)
	}
	if got := describe(complete("$qb->getParameter('app.")); strings.Contains(got, "app.admin_email") {
		t.Errorf("a QueryBuilder's getParameter offers container parameters: %s", got)
	}
	if got := describe(complete("Autowire('%kernel.pro")); got != "kernel.project_dir=kernel.project_dir%(Project root directory)" {
		t.Errorf("Autowire value: got %s", got)
	}
	if got := describe(complete("env: 'DATA")); got != "DATABASE_URL=DATABASE_URL(.env)" {
		t.Errorf("Autowire env: got %s", got)
	}
	if got := describe(complete("'%env(int:APP_")); got != "APP_ENV=APP_ENV)%(.env)" {
		t.Errorf("env reference: got %s", got)
	}
}

func TestGetYAMLCompletions(t *testing.T) {
	root := t.TempDir()
	src := "parameters:\n    app.port: 8080\nservices:\n    App\\Server:\n        arguments: ['%app.', '%env(int:PO']\n"
	for rel, content := range map[string]string{".env": "PORT=80\n", "config/services.yaml": src} {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	uri := symbols.PathToURI(filepath.Join(root, "config/services.yaml"))
	idx := symbols.NewIndex()
	complete := func(framework, uri, anchor string) string {
		ca := container.NewContainerAnalyzer(idx, root, framework)
		if err := ca.Analyze(); err != nil {
			t.Fatal(err)
		}
		p := NewProvider(idx, ca, framework)
		p.SetEnvKeys(frameworklaravel.NewEnvKeys(root))
		i := strings.Index(src, anchor) + len(anchor)
		pos := protocol.Position{Line: strings.Count(src[:i], "\n"), Character: i - strings.LastIndex(src[:i], "\n") - 1}
		var out []string
		for _, it := range p.GetYAMLCompletions(uri, src, pos) {
			out = append(out, it.Label+"="+it.TextEdit.NewText)
		}
		return strings.Join(out, " ")
	}
	if got := complete("symfony", uri, "'%app."); got != "app.port=app.port%" {
		t.Errorf("parameter: got %s", got)
	}
	if got := complete("symfony", uri, "int:PO"); got != "PORT=PORT)%" {
		t.Errorf("env key: got %s", got)
	}
	if got := complete("symfony", uri, "argu"); got != "" {
		t.Errorf("outside a reference: got %s", got)
	}
	if got := complete("symfony", symbols.PathToURI(filepath.Join(root, "ci.yaml")), "'%app."); got != "" {
		t.Errorf("a YAML file outside config/: got %s", got)
	}
	if got := complete("laravel", uri, "'%app."); got != "" {
		t.Errorf("outside Symfony: got %s", got)
	}
}
