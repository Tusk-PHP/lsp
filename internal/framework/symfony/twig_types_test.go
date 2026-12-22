package symfony

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// twigVendor is the part of Symfony and Twig the templates' types need.
const twigVendor = `<?php
namespace Symfony\Bundle\FrameworkBundle\Controller {
    abstract class AbstractController {
        protected function render(string $view, array $parameters = []) {}
        protected function renderView(string $view, array $parameters = []): string {}
        protected function renderBlock(string $view, string $block, array $parameters = []) {}
        protected function stream(string $view, array $parameters = []) {}
        protected function createForm(string $type): \Symfony\Component\Form\FormInterface {}
    }
}
namespace Symfony\Component\Form {
    interface FormInterface {}
    class FormView { public array $vars = []; public ?FormView $parent = null; }
}
namespace Symfony\Bridge\Twig {
    class AppVariable {
        public function getUser(): ?\App\Entity\User {}
        public function getDebug(): bool {}
        public function setDebug(bool $debug): void {}
    }
}
namespace Symfony\Bridge\Twig\Attribute { class Template {} }
namespace Symfony\Bridge\Twig\Mime {
    class TemplatedEmail {
        public function to(string $to): static {}
        public function htmlTemplate(?string $template): static {}
        public function context(array $context): static {}
    }
}
namespace Twig { class Environment { public function render($name, array $context = []): string {} } }
`

const twigEntities = `<?php
namespace App\Entity;

class User { public string $email; }

/** A product. */
class Product {
    public string $sku;
    private string $name;
    public static int $count = 0;
    /** The product's name. */
    public function getName(): string { return $this->name; }
    public function getPrice(): Money {}
    public function isActive(): bool {}
    public function hasStock(): bool {}
    public function owner(): User {}
    /** @return array<string, Product> */
    public function getRelated(): array {}
    public function priceIn(string $currency): Money {}
    public function setName(string $name): void {}
    public function touch(): void {}
    protected function getSecret(): string {}
    public function __toString(): string {}
}

class Money { public int $amount; public string $currency; }
class Box extends \ArrayObject { public function offsetGet($k): Money {} }
`

// twigProject writes a Symfony project and indexes its PHP, and returns
// what types its templates.
func twigProject(t testing.TB, files map[string]string) (root string, types *TwigTypes, r *resolve.Resolver) {
	t.Helper()
	root = t.TempDir()
	idx := symbols.NewIndex()
	data := NewTwigData()
	idx.IndexFile("file:///vendor/symfony.php", twigVendor)
	all := map[string]string{"src/Entity/entities.php": twigEntities}
	for rel, content := range files {
		all[rel] = content
	}
	for rel, content := range all {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(rel, ".php") {
			idx.IndexFile(symbols.PathToURI(path), content)
			data.IndexFile(symbols.PathToURI(path), content)
		}
	}
	types = &TwigTypes{Data: data, Templates: NewTemplates(root, idx), Index: idx, ServiceClass: func(id string) string {
		if id == `App\Cart` {
			return id
		}
		return ""
	}}
	return root, types, resolve.NewEngine(idx).Resolver()
}

func twigFile(root, rel string) string {
	return symbols.PathToURI(filepath.Join(root, filepath.FromSlash(rel)))
}

// twigTypeString writes a type with each field of a shape.
func twigTypeString(rt resolve.ResolvedType) string {
	if rt.IsEmpty() {
		return "?"
	}
	return strings.NewReplacer(`App\Entity\`, "", `Symfony\Component\Form\`, "").Replace(rt.FullString())
}

func describeTwigVars(vars []TwigVar) string {
	parts := make([]string, len(vars))
	for i, v := range vars {
		parts[i] = v.Name + ": " + twigTypeString(v.Type)
	}
	return strings.Join(parts, ", ")
}

// Each way of writing the array passed gives the template its variables,
// with the types they have where they're passed.
func TestTwigDataIsRead(t *testing.T) {
	tests := []struct{ name, body, want string }{
		{"an array", `$this->render('a.html.twig', ['product' => $product, 'n' => 1]);`, "product: Product, n: int"},
		{"a variable's array", `$data = ['product' => $product]; $this->render('a.html.twig', $data);`, "product: Product"},
		{"items set after", `$data = ['a' => 1]; $data['product'] = $product; $data[$x] = 1; $data[] = 2; $other['b'] = 1; $this->render('a.html.twig', $data); $data['late'] = 1;`, "a: int, product: Product"},
		{"a spread", `$data = ['a' => 1]; $this->render('a.html.twig', ['b' => 'x', ...$data]);`, "b: string, a: int"},
		{"a union", `$data = ['a' => 1]; $this->render('a.html.twig', $data + ['b' => 'x']);`, "a: int, b: string"},
		{"array_merge", `$data = ['a' => 1]; $this->render('a.html.twig', array_merge($data, ['b' => 'x']));`, "a: int, b: string"},
		{"compact", `$n = 1; $this->render('a.html.twig', compact('product', 'n', $x));`, "product: Product, n: int"},
		{"a method's shape", `$this->render('a.html.twig', $this->shape());`, "user: User, total: int"},
		{"an array of unknown items", `$this->render('a.html.twig', $unknown);`, ""},
		{"a sum of something else", `$this->render('a.html.twig', $a . $b);`, ""},
		{"a value of unknown type", `$this->render('a.html.twig', ['x' => $unknown]);`, "x: ?"},
		{"keys no template can read", `$this->render('a.html.twig', ['a-b' => 1, 2 => 1, '' => 1, $k => 2, 'last']);`, ""},
		{"a form is passed as its view", `$this->render('a.html.twig', ['form' => $this->createForm('x'), 'p' => $product]);`, "form: FormView, p: Product"},
		{"Twig itself passes the form", `$twig->render('a.html.twig', ['form' => $this->createForm('x')]);`, "form: FormInterface"},
		{"an email", `(new \Symfony\Bridge\Twig\Mime\TemplatedEmail())->to('x')->htmlTemplate('a.html.twig')->context(['p' => $product]);`, "p: Product"},
		{"something else's render()", `$product->render('a.html.twig', ['p' => $product]);`, ""},
		{"an unknown object's render()", `$unknown->render('a.html.twig', ['p' => $product]);`, ""},
		{"several renders", `$this->render('a.html.twig', ['v' => $product]); $this->render('a.html.twig', ['v' => new User(), 'w' => 1]);`, "v: Product|User, w: int"},
		{"a variable of unknown type", `$this->render('a.html.twig', ["x" => $this->mixed()]);`, "x: ?"},
		{"nested spreads", `$this->render('a.html.twig', [...[...[...['a' => 1]]]]);`, "a: int"},
		{"itself", `$data = ['a' => 1]; $data = array_merge($data, ['b' => 1]); $this->render('a.html.twig', $data);`, "a: int, b: int"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root, types, r := twigProject(t, map[string]string{
				"templates/a.html.twig": "",
				"src/C.php": `<?php
namespace App;
use App\Entity\{Product, User};
class C extends \Symfony\Bundle\FrameworkBundle\Controller\AbstractController {
    /** @return array{user: User, total: int} */
    private function shape(): array {}
    private function mixed(): mixed {}
    function f(Product $product, \Twig\Environment $twig, $unknown) { ` + tt.body + ` }
}`,
			})
			if got := describeTwigVars(types.passed(r, twigFile(root, "templates/a.html.twig"))); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

func TestTwigTemplateAttribute(t *testing.T) {
	root, types, r := twigProject(t, map[string]string{
		"templates/a.html.twig": "", "templates/b.html.twig": "",
		"src/C.php": `<?php
namespace App;
use App\Entity\{Product, User};
use Symfony\Bridge\Twig\Attribute\Template;
class C {
    #[Template('a.html.twig')]
    function a(Product $p, \Symfony\Component\Form\FormInterface $form) { return ['p' => $p, 'form' => $form]; }
    #[\Other\Template('b.html.twig')]
    function b(Product $p) { return ['p' => $p]; }
}`,
	})
	if got := describeTwigVars(types.passed(r, twigFile(root, "templates/a.html.twig"))); got != "p: Product, form: FormView" {
		t.Errorf("a.html.twig gets %s", got)
	}
	if got := types.passed(r, twigFile(root, "templates/b.html.twig")); len(got) != 0 {
		t.Errorf("another package's attribute gave variables: %s", describeTwigVars(got))
	}
}

// What a template gets follows the files that render it, and an unchanged
// project answers from what was worked out before.
func TestTwigTypesFollowChanges(t *testing.T) {
	const controller = `<?php
class C extends \Symfony\Bundle\FrameworkBundle\Controller\AbstractController {
    function f() { $this->render('a.html.twig', ['n' => %s]); }
}`
	root, types, r := twigProject(t, map[string]string{
		"templates/a.html.twig": "",
		"templates/b.html.twig": "",
		"src/C.php":             fmt.Sprintf(controller, "1"),
	})
	a, c := twigFile(root, "templates/a.html.twig"), twigFile(root, "src/C.php")
	first := types.passed(r, a)
	if got := describeTwigVars(first); got != "n: int" {
		t.Fatalf("got %s", got)
	}
	if again := types.passed(r, a); &again[0] != &first[0] {
		t.Error("an unchanged project worked the variables out again")
	}
	if site := first[0].Sites[0]; site.URI != c || site.Range.Start.Line != 2 || site.Range.End.Character-site.Range.Start.Character != 1 {
		t.Errorf("site = %+v, want the key's name, without its quotes", site)
	}
	edited := fmt.Sprintf(controller, "'x'")
	types.Index.IndexFile(c, edited)
	types.Data.IndexFile(c, edited)
	if got := describeTwigVars(types.passed(r, a)); got != "n: string" {
		t.Errorf("after an edit: %s", got)
	}
	if got := types.passed(r, twigFile(root, "templates/b.html.twig")); got != nil {
		t.Errorf("a template nobody renders gets %s", describeTwigVars(got))
	}
	if got := types.passed(r, c); got != nil {
		t.Errorf("a file that isn't a template gets %s", describeTwigVars(got))
	}
	// Renders of a file that is gone, before the index hears of it.
	types.Index.RemoveFile(c)
	if err := os.Remove(filepath.Join(root, "src/C.php")); err != nil {
		t.Fatal(err)
	}
	if got := types.passed(r, a); len(got) != 0 {
		t.Errorf("a deleted file still passes %s", describeTwigVars(got))
	}
}

func TestTwigGlobals(t *testing.T) {
	root, types, _ := twigProject(t, map[string]string{
		"config/packages/twig.yaml": `twig:
    globals:
        cart: '@App\Cart'
        quoted: "@App\\Cart"
        unknown: '@app.missing'
        class: '@App\Entity\User'
        optional: '@?App\Cart'
        at: '@@name'
        expression: "@=service('x')"
        param: '%locale%'
        bare: %locale%
        site_name: Shop   # shown in the title
        'title': "Shop: the best"
        year: 2026
        rate: 0.5
        on: true
        nothing: ~
        links:
            home: /
        langs: [en, es]
        not-a-name: 1
        no value
`,
	})
	want := `cart: App\Cart, quoted: App\Cart, unknown: ?, class: User, optional: App\Cart, at: string, expression: ?, param: ?, bare: ?, ` +
		`site_name: string, title: string, year: int, rate: float, on: bool, nothing: ?, links: array, langs: array, app: Symfony\Bridge\Twig\AppVariable`
	vars := types.globals()
	if got := describeTwigVars(vars); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	title := vars[10].Sites[0]
	if title.URI != twigFile(root, "config/packages/twig.yaml") || title.Range.Start.Line != 12 || title.Range.Start.Character != 9 || title.Range.End.Character != 14 {
		t.Errorf("title is declared at %+v", title)
	}
}

// An app can put its own object in place of Symfony's app.
func TestTwigAppGlobalOverridden(t *testing.T) {
	_, types, _ := twigProject(t, map[string]string{"config/packages/twig.yaml": "twig:\n    globals:\n        app: '@App\\Cart'\n"})
	if got := describeTwigVars(types.globals()); got != `app: App\Cart` {
		t.Errorf("got %s", got)
	}
	var none *Templates
	if none.NamesOf("file:///a.html.twig") != nil || none.globals() != nil {
		t.Error("no templates have names or globals")
	}
}

// A file answers for the names it renders under, not one another file wins.
func TestTemplateNamesOf(t *testing.T) {
	root, idx := writeTemplateProject(t)
	templates := NewTemplates(root, idx)
	for rel, want := range map[string]string{
		"templates/product/show.html.twig":                    "product/show.html.twig",
		"templates/bundles/AcmeDemoBundle/layout.html.twig":   "@AcmeDemo/layout.html.twig",
		"vendor/acme/demo-bundle/templates/layout.html.twig":  "@!AcmeDemo/layout.html.twig",
		"vendor/acme/demo-bundle/templates/missing.html.twig": "",
	} {
		names := templates.NamesOf(twigFile(root, rel))
		slices.Sort(names)
		if got := strings.Join(names, " "); got != want {
			t.Errorf("NamesOf(%s) = %s, want %s", rel, got, want)
		}
	}
}

// Data that merges itself over and over is read up to a bound: each step
// here would double the work.
func TestTwigDataIsBounded(t *testing.T) {
	body := "$d0 = ['a' => 1];\n"
	for i := range 40 {
		body += fmt.Sprintf("$d%d = array_merge($d%d, $d%d);\n", i+1, i, i)
	}
	root, types, r := twigProject(t, map[string]string{
		"templates/a.html.twig": "",
		"src/C.php":             "<?php\nclass C extends \\Symfony\\Bundle\\FrameworkBundle\\Controller\\AbstractController { function f() {\n" + body + "$this->render('a.html.twig', ['b' => 2, ...$d40]);\n} }\n",
	})
	vars := types.passed(r, twigFile(root, "templates/a.html.twig"))
	if len(vars) == 0 || vars[0].Name != "b" {
		t.Fatalf("got %s", describeTwigVars(vars))
	}
	for _, v := range vars {
		if len(v.Sites) > maxTwigDataReads {
			t.Errorf("%s has %d sites", v.Name, len(v.Sites))
		}
	}
}
