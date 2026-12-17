package analyzer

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

func TestDefinitionSymfonyTemplate(t *testing.T) {
	root := t.TempDir()
	show := filepath.Join(root, "templates/product/show.html.twig")
	if err := os.MkdirAll(filepath.Dir(show), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(show, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	idx := symbols.NewIndex()
	idx.IndexFile("file:///vendor/AbstractController.php", "<?php\nnamespace Symfony\\Bundle\\FrameworkBundle\\Controller;\nabstract class AbstractController {}\n")
	src := `<?php
namespace App\Controller;
use Symfony\Bridge\Twig\Attribute\Template;
use Symfony\Bundle\FrameworkBundle\Controller\AbstractController;
class ProductController extends AbstractController {
    #[Template('product/show.html.twig')]
    public function show() {}
    public function index() {
        $this->render('product/show.html.twig');
        $this->render('product/missing.html.twig');
    }
}
`
	uri := symbols.PathToURI(filepath.Join(root, "src/Controller/ProductController.php"))
	idx.IndexFile(uri, src)
	a := NewAnalyzer(idx, container.NewContainerAnalyzer(idx, root, "symfony"))
	a.SetSymfonyTemplates(frameworksymfony.NewTemplates(root, idx))
	at := func(anchor string) protocol.Position {
		i := strings.Index(src, anchor) + len(anchor) - 3
		return protocol.Position{Line: strings.Count(src[:i], "\n"), Character: i - strings.LastIndex(src[:i], "\n") - 1}
	}
	for _, anchor := range []string{"Template('product/show", "render('product/show"} {
		if loc := a.FindDefinition(uri, src, at(anchor)); loc == nil || loc.URI != symbols.PathToURI(show) {
			t.Errorf("%s: got %+v", anchor, loc)
		}
	}
	if loc := a.FindDefinition(uri, src, at("render('product/missing")); loc != nil && strings.HasSuffix(loc.URI, ".twig") {
		t.Errorf("a missing template went to %+v", loc)
	}
}
