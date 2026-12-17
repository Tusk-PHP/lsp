package completion

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/container"
	frameworksymfony "github.com/Tusk-PHP/lsp/internal/framework/symfony"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestSymfonyTemplateCompletion(t *testing.T) {
	root := t.TempDir()
	for _, rel := range []string{"templates/product/show.html.twig", "templates/product/list.html.twig", "templates/base.html.twig"} {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	idx := symbols.NewIndex()
	idx.IndexFile("file:///vendor/AbstractController.php", "<?php\nnamespace Symfony\\Bundle\\FrameworkBundle\\Controller;\nabstract class AbstractController {}\n")
	src := `<?php
namespace App\Controller;
use Symfony\Bridge\Twig\Attribute\Template;
use Symfony\Bundle\FrameworkBundle\Controller\AbstractController;
class ProductController extends AbstractController {
    #[Template('product/s')]
    public function show() {}
    public function index() {
        return $this->render('product/');
    }
}
`
	uri := symbols.PathToURI(filepath.Join(root, "src/Controller/ProductController.php"))
	idx.IndexFile(uri, src)
	p := NewProvider(idx, container.NewContainerAnalyzer(idx, root, "symfony"), "symfony")
	p.SetSymfonyTemplates(frameworksymfony.NewTemplates(root, idx))
	complete := func(anchor string) string {
		i := strings.Index(src, anchor) + len(anchor)
		pos := protocol.Position{Line: strings.Count(src[:i], "\n"), Character: i - strings.LastIndex(src[:i], "\n") - 1}
		var out []string
		for _, it := range p.GetCompletions(uri, src, pos) {
			out = append(out, it.Label)
		}
		return strings.Join(out, " ")
	}
	if got := complete("render('product/"); got != "product/list.html.twig product/show.html.twig" {
		t.Errorf("render: got %q", got)
	}
	if got := complete("Template('product/s"); got != "product/show.html.twig" {
		t.Errorf("#[Template]: got %q", got)
	}
}
