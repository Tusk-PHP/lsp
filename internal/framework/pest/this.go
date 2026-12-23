package pest

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// defaultTestCase is the class of a test nothing else is bound to.
const defaultTestCase = `PHPUnit\Framework\TestCase`

// ClosureThis is what `$this` is in a closure given to it(), test(),
// beforeEach() or afterEach(), or to the beforeEach() or afterEach() of a
// uses() or pest() call. It is the resolver's ClosureThis hook. Those given to
// beforeAll() and afterAll() run before and after there is a test case: they
// have no `$this`, and neither has describe()'s own.
func (b *Bindings) ClosureThis(r *resolve.Resolver, site resolve.ClosureThisSite) resolve.ResolvedType {
	switch call := site.Call.(type) {
	case *ast.Call:
		switch functionName(site.Source, call) {
		case "it", "test", "beforeeach", "aftereach":
		default:
			return resolve.ResolvedType{}
		}
		classes := b.For(site.URI)
		// Another library, or the project, may have a function of that name.
		// Without the packages installed, a binding tells Pest is used.
		if site.Callee == nil && len(classes) == 0 || site.Callee != nil && !strings.Contains(site.Callee.URI, "/pestphp/pest/") {
			return resolve.ResolvedType{}
		}
		return testCase(r.Index, classes)
	case *ast.MethodCall:
		switch token.FoldName(call.Name.Bounds().Text(site.Source)) {
		case "beforeeach", "aftereach":
		default:
			return resolve.ResolvedType{}
		}
		c, ok := configurationOf(site.Source, site.File, call.Object)
		if !ok {
			return resolve.ResolvedType{}
		}
		return testCase(r.Index, c.classes)
	}
	return resolve.ResolvedType{}
}

// testCase is the type of a test bound to classes: the one that is a class,
// or PHPUnit's TestCase, with the traits. A name the index doesn't know is
// taken for the class, so what it may have isn't looked up on another.
func testCase(index *symbols.Index, classes []string) resolve.ResolvedType {
	class := defaultTestCase
	var traits []resolve.ResolvedType
	for _, name := range classes {
		sym := index.LookupFold(name, (*symbols.Symbol).IsClassLike)
		switch {
		case sym == nil:
			class = name
		case sym.Kind == symbols.KindTrait:
			traits = append(traits, resolve.ResolvedType{FQN: sym.FQN})
		default:
			class = sym.FQN
		}
	}
	rt := resolve.ResolvedType{FQN: class}
	if len(traits) > 0 {
		rt.Intersection = append([]resolve.ResolvedType{{FQN: class}}, traits...)
	}
	return rt
}
