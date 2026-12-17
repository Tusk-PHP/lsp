package symfony

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/php/ast"
	phpparser "github.com/Tusk-PHP/lsp/internal/php/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestParameterArg(t *testing.T) {
	const bag = `Symfony\Component\DependencyInjection\ParameterBag\ContainerBagInterface`
	cases := []struct {
		src  string
		want string // "kind name partial close", or "" for none
	}{
		{`$this->getParameter('app.na|me');`, "param app.name app.na "},
		{`$container->hasParameter('|');`, "param   "},
		{`$qb->getParameter('|');`, ""},
		{`$unknown->getParameter('|');`, ""},
		{`Foo::getParameter('app.|');`, ""},
		{`$this->getParameter(|);`, ""},
		{`$this->getParameter('a', 'app.|');`, ""},
		{`$bag->get('kernel.|');`, "param kernel. kernel. "},
		{`$other->get('kernel.|');`, ""},
		{`param('app.|');`, "param app. app. "},
		{`env('DATABASE_|');`, "env DATABASE_ DATABASE_ "},
		{`trans('app.|');`, ""},
		{`#[Autowire(param: 'app.|')] function f() {}`, "param app. app. "},
		{`#[Autowire(env: 'APP_|')] function f() {}`, "env APP_ APP_ "},
		{`#[Autowire('%kernel.pro|')] function f() {}`, "param kernel.pro kernel.pro %"},
		{`#[Autowire(value: '%kernel.project_dir|%/var')] function f() {}`, "param kernel.project_dir kernel.project_dir "},
		{`#[Autowire('%env(int:PO|')] function f() {}`, "env PO PO )%"},
		{`#[Autowire('%env(resolve:DATABASE_URL|)%')] function f() {}`, "env DATABASE_URL DATABASE_URL "},
		{`#[Autowire('%e|nv(X)%')] function f() {}`, ""},
		{`#[Autowire('@app.|')] function f() {}`, ""},
		{`#[Autowire(service: 'app.|')] function f() {}`, ""},
		{`#[Route('/app|')] function f() {}`, ""},
	}
	idx := symbols.NewIndex()
	idx.IndexFile("file:///src/HomeController.php", `<?php
namespace App\Controller;
class HomeController extends \Symfony\Bundle\FrameworkBundle\Controller\AbstractController {}
`)
	kinds := map[ParameterKind]string{ParameterContainer: "param", ParameterEnv: "env"}
	for _, c := range cases {
		src := "<?php\n" + strings.Replace(c.src, "|", "", 1)
		off := uint32(len("<?php\n") + strings.Index(c.src, "|"))
		tree := phpparser.Parse(src, token.Latest)
		arg, ok := ast.CallArgAt(tree, src, off)
		if !ok {
			arg, ok = ast.AttributeArgAt(tree, src, off)
		}
		var got string
		if ok {
			receiverType := func(e ast.Expr) string {
				switch e.Bounds().Text(src) {
				case "$bag":
					return bag
				case "$this":
					return `App\Controller\HomeController`
				case "$container":
					return `Symfony\Component\DependencyInjection\ContainerInterface`
				case "$qb":
					return `Doctrine\ORM\QueryBuilder`
				}
				return ""
			}
			if ctx, ok := ParameterArg(idx, arg, receiverType); ok {
				got = kinds[ctx.Kind] + " " + ctx.Name + " " + ctx.Partial + " " + ctx.Close
			}
		}
		if got != c.want {
			t.Errorf("%s: got %q, want %q", c.src, got, c.want)
		}
	}
}

func TestIsParameterBag(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///vendor/bag.php", `<?php
namespace Symfony\Component\DependencyInjection\ParameterBag;
interface ParameterBagInterface {}
class ParameterBag implements ParameterBagInterface {}
class FrozenParameterBag extends ParameterBag {}
`)
	for fqn, want := range map[string]bool{
		`Symfony\Component\DependencyInjection\ParameterBag\FrozenParameterBag`:     true,
		`\Symfony\Component\DependencyInjection\ParameterBag\ContainerBagInterface`: true,
		`Psr\Container\ContainerInterface`:                                          false,
		"":                                                                          false,
	} {
		if got := IsParameterBag(idx, fqn); got != want {
			t.Errorf("IsParameterBag(%q) = %v, want %v", fqn, got, want)
		}
	}
}
