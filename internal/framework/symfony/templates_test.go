package symfony

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	phpparser "github.com/Tusk-PHP/parser/parser"
	"github.com/Tusk-PHP/parser/token"
)

func writeTemplateProject(t *testing.T) (string, *symbols.Index) {
	t.Helper()
	root := t.TempDir()
	write := func(rel, content string) string {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write("config/bundles.php", "<?php\nreturn [\n    Acme\\DemoBundle\\AcmeDemoBundle::class => ['all' => true],\n    Acme\\Legacy\\LegacyBundle::class => ['dev' => true],\n];\n")
	write("templates/base.html.twig", "")
	write("templates/product/show.html.twig", "")
	write("templates/product/notes.md", "")
	write("templates/bundles/AcmeDemoBundle/layout.html.twig", "override")
	demo := write("vendor/acme/demo-bundle/src/AcmeDemoBundle.php", "<?php\nnamespace Acme\\DemoBundle;\nclass AcmeDemoBundle {}\n")
	write("vendor/acme/demo-bundle/templates/layout.html.twig", "bundle")
	write("vendor/acme/demo-bundle/templates/cart/index.html.twig", "")
	legacy := write("vendor/acme/legacy/LegacyBundle.php", "<?php\nnamespace Acme\\Legacy;\nclass LegacyBundle {}\n")
	write("vendor/acme/legacy/Resources/views/old.html.twig", "")
	idx := symbols.NewIndex()
	for _, path := range []string{demo, legacy} {
		content, _ := os.ReadFile(path)
		idx.IndexFile(symbols.PathToURI(path), string(content))
	}
	return root, idx
}

func TestTemplates(t *testing.T) {
	root, idx := writeTemplateProject(t)
	templates := NewTemplates(root, idx)
	var names []string
	for _, tpl := range templates.Matching("") {
		names = append(names, tpl.Name)
	}
	want := "@AcmeDemo/cart/index.html.twig @AcmeDemo/layout.html.twig @Legacy/old.html.twig base.html.twig product/show.html.twig"
	if got := strings.Join(names, " "); got != want {
		t.Errorf("templates:\n got %s\nwant %s", got, want)
	}
	if got := templates.Matching("product/"); len(got) != 1 || got[0].Name != "product/show.html.twig" {
		t.Errorf("Matching(product/) = %+v", got)
	}
	override := symbols.PathToURI(filepath.Join(root, "templates/bundles/AcmeDemoBundle/layout.html.twig"))
	if tpl := templates.Find("@AcmeDemo/layout.html.twig"); tpl == nil || tpl.URI != override {
		t.Errorf("the app's override should win: got %+v", tpl)
	}
	if templates.Find("missing.html.twig") != nil || templates.Find("") != nil {
		t.Error("a missing template was found")
	}

	added := filepath.Join(root, "templates/new.html.twig")
	if err := os.WriteFile(added, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	templates.FilesChanged([]string{filepath.Join(root, "src/Controller.php")})
	if templates.Find("new.html.twig") != nil {
		t.Error("a PHP file change re-read the templates")
	}
	templates.FilesChanged([]string{added})
	if templates.Find("new.html.twig") == nil {
		t.Error("a new template was not found after FilesChanged")
	}

	// An edit to a known template keeps the list; deleting one drops it.
	base := filepath.Join(root, "templates/base.html.twig")
	if err := os.WriteFile(filepath.Join(root, "templates/unseen.html.twig"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	templates.FilesChanged([]string{base})
	if templates.Find("unseen.html.twig") != nil {
		t.Error("editing a known template re-read the list")
	}
	if err := os.Remove(base); err != nil {
		t.Fatal(err)
	}
	templates.FilesChanged([]string{base})
	if templates.Find("base.html.twig") != nil || templates.Find("unseen.html.twig") == nil {
		t.Error("deleting a template didn't re-read the list")
	}
}

func TestTemplatesReadBeforeABundleIsIndexed(t *testing.T) {
	root, full := writeTemplateProject(t)
	idx := symbols.NewIndex()
	templates := NewTemplates(root, idx)
	if templates.Find("@AcmeDemo/cart/index.html.twig") != nil {
		t.Fatal("a bundle's templates were found before it was indexed")
	}
	sym := full.Lookup(`Acme\DemoBundle\AcmeDemoBundle`)
	path, _ := symbols.URIToPath(sym.URI)
	content, _ := os.ReadFile(path)
	idx.IndexFile(sym.URI, string(content))
	templates.Invalidate()
	if templates.Find("@AcmeDemo/cart/index.html.twig") == nil {
		t.Error("Invalidate after indexing didn't pick up the bundle's templates")
	}
}

func TestTemplateNameArg(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///vendor/fw.php", `<?php
namespace Symfony\Bundle\FrameworkBundle\Controller;
abstract class AbstractController {}
`)
	idx.IndexFile("file:///src/c.php", `<?php
namespace App;
class ProductController extends \Symfony\Bundle\FrameworkBundle\Controller\AbstractController {}
`)
	types := map[string]string{"$this": `App\ProductController`, "$twig": `\Twig\Environment`, "$email": `Symfony\Bridge\Twig\Mime\TemplatedEmail`, "$menu": `Knp\Menu\Renderer`, "$either": `Knp\Menu\Renderer Twig\Environment`}
	resolveClass := func(name string) string {
		if name == "Template" {
			return `Symfony\Bridge\Twig\Attribute\Template`
		}
		return name
	}
	cases := map[string]bool{
		`$this->render('|');`:                           true,
		`$either->render('|');`:                         true,
		`$this->renderView('a|');`:                      true,
		`$this->render('a', ['x' => '|']);`:             false,
		`$this->render(|);`:                             false,
		`$this->redirect('|');`:                         false,
		`$twig->render('|');`:                           true,
		`$twig->load('|');`:                             true,
		`$email->htmlTemplate('|');`:                    true,
		`$menu->render('|');`:                           false,
		`#[Template('|')] function f() {}`:              true,
		`#[Template(template: '|')] function f() {}`:    true,
		`#[Template('a', vars: ['|'])] function f() {}`: false,
		`#[Route('|')] function f() {}`:                 false,
	}
	for code, want := range cases {
		src := "<?php\n" + strings.Replace(code, "|", "", 1)
		off := uint32(len("<?php\n") + strings.Index(code, "|"))
		tree := phpparser.Parse(src, token.Latest)
		arg, ok := ast.CallArgAt(tree, src, off)
		if !ok {
			arg, ok = ast.AttributeArgAt(tree, src, off)
		}
		receiverClasses := func(e ast.Expr) []string { return strings.Split(types[e.Bounds().Text(src)], " ") }
		if got := ok && TemplateNameArg(idx, arg, receiverClasses, resolveClass); got != want {
			t.Errorf("%s: got %v, want %v", code, got, want)
		}
	}
}

func TestTemplatesPath(t *testing.T) {
	root := t.TempDir()
	templates := NewTemplates(root, symbols.NewIndex())
	for uri, want := range map[string]string{
		symbols.PathToURI(filepath.Join(root, "src", "C.php")): "src/C.php",
		"file:///elsewhere/C.php":                              "/elsewhere/C.php",
		"untitled:C":                                           "untitled:C",
	} {
		if got := templates.Path(uri); got != want {
			t.Errorf("Path(%s) = %s, want %s", uri, got, want)
		}
	}
}

// @!Namespace names a bundle's own template past the app's override, and is
// offered only once typed.
func TestTemplatesBundleOriginal(t *testing.T) {
	root, idx := writeTemplateProject(t)
	templates := NewTemplates(root, idx)
	bundle := symbols.PathToURI(filepath.Join(root, "vendor/acme/demo-bundle/templates/layout.html.twig"))
	if got := templates.Find("@!AcmeDemo/layout.html.twig"); got == nil || got.URI != bundle {
		t.Errorf("Find(@!AcmeDemo/layout.html.twig) = %+v, want the bundle's own file", got)
	}
	if got := templates.Find("@AcmeDemo/layout.html.twig"); got == nil || got.URI == bundle {
		t.Errorf("Find(@AcmeDemo/layout.html.twig) = %+v, want the app's override", got)
	}
	var names []string
	for _, tpl := range templates.Matching("@!") {
		names = append(names, tpl.Name)
	}
	if want := "@!AcmeDemo/cart/index.html.twig @!AcmeDemo/layout.html.twig @!Legacy/old.html.twig"; strings.Join(names, " ") != want {
		t.Errorf("Matching(@!) = %v, want %s", names, want)
	}
	for _, tpl := range templates.Matching("@") {
		if strings.HasPrefix(tpl.Name, "@!") {
			t.Errorf("Matching(@) offers %s", tpl.Name)
		}
	}
	if templates.Find("@!AcmeDemo/missing.html.twig") != nil {
		t.Error("found a template the bundle doesn't have")
	}
}

// twig.paths adds folders, under a namespace or the main one, and a change
// to twig.yaml reads them again.
func TestTemplatesTwigPaths(t *testing.T) {
	root, idx := writeTemplateProject(t)
	write := func(rel, content string) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("emails/welcome.html.twig", "")
	write("legacy/old/page.html.twig", "")
	write("shared/base.html.twig", "shared wins over templates/")
	// A link inside the project to a folder outside it.
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(outside, "inner"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "inner", "secret.html.twig"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	write("config/packages/twig.yaml", `twig:
    default_path: '%kernel.project_dir%/templates'
    paths:
        '%kernel.project_dir%/emails': email   # namespaced
        '%kernel.project_dir%/legacy': ~
        'shared': null
        '%env(THEMES_DIR)%': theme
        '/': root
        '%kernel.project_dir%/../outside': outside
        'escape/inner': escaped

when@test:
    twig:
        strict_variables: true
`)
	templates := NewTemplates(root, idx)
	for name, rel := range map[string]string{
		"@email/welcome.html.twig": "emails/welcome.html.twig",
		"old/page.html.twig":       "legacy/old/page.html.twig",
		"base.html.twig":           "shared/base.html.twig",
		"product/show.html.twig":   "templates/product/show.html.twig",
	} {
		if got := templates.Find(name); got == nil || got.URI != symbols.PathToURI(filepath.Join(root, rel)) {
			t.Errorf("Find(%s) = %+v, want %s", name, got, rel)
		}
	}
	for _, ns := range []string{"@root/", "@outside/", "@escaped/"} {
		if got := templates.Matching(ns); len(got) != 0 {
			t.Errorf("a folder outside the project was read: Matching(%s) = %+v", ns, got)
		}
	}
	if got := templates.Matching("@email/"); len(got) != 1 {
		t.Errorf("Matching(@email/) = %+v", got)
	}

	write("config/packages/twig.yaml", "twig:\n    paths:\n        - 'emails'\n")
	templates.FilesChanged([]string{filepath.Join(root, "config/packages/twig.yaml")})
	if templates.Find("@email/welcome.html.twig") != nil || templates.Find("welcome.html.twig") == nil {
		t.Error("a change to twig.yaml wasn't read: want emails/ in the main namespace now")
	}
}
