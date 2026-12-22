package shopware

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/resolve"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/ast"
)

const searchStub = `<?php
namespace Shopware\Core\Framework\DataAbstractionLayer\Search {
    class Criteria {
        public function __construct(?array $ids = null) {}
        public function addAssociation(string $path): self {}
        public function addAssociations(array $paths): self {}
        public function getAssociation(string $path): Criteria {}
        public function addFilter(...$q): self {}
        public function addSorting(...$s): self {}
        public function addAggregation(...$a): self {}
        public function addFields(array $fields): self {}
        public function setTitle(?string $title): self {}
    }
}
namespace Shopware\Core\Framework\DataAbstractionLayer\Search\Filter {
    abstract class Filter {}
    class EqualsFilter extends Filter { public function __construct(protected string $field, protected $value) {} }
    class OrFilter extends Filter { public function __construct(array $queries = []) {} }
}
namespace Shopware\Core\Framework\DataAbstractionLayer\Search\Sorting { class FieldSorting { public function __construct(protected string $field, protected string $direction = 'ASC') {} } }
namespace Shopware\Core\Framework\DataAbstractionLayer\Search\Aggregation { abstract class Aggregation { public function __construct(protected string $name, protected string $field) {} } class SumAggregation extends Aggregation {} }
namespace Shopware\Core\Framework\DataAbstractionLayer\Dbal\Common { class RepositoryIterator { public function __construct($repository, $context, $criteria = null) {} } }
namespace Shopware\Core\System\SalesChannel\Entity {
    /** @template T */
    class SalesChannelRepository { public function search($criteria, $context) {} }
}
namespace Shopware\Core\Framework\DataAbstractionLayer {
    /** @template T */
    class EntityRepository { public function search($criteria, $context) {} public function searchIds($criteria, $context) {} }
}
namespace Shopware\Core\Content\Product { class ProductCollection {} class ManufacturerCollection {} }
`

const finderHead = `<?php
namespace Swag;
use Shopware\Core\Framework\DataAbstractionLayer\{EntityRepository, EntityCollection};
use Shopware\Core\Framework\DataAbstractionLayer\Dbal\Common\RepositoryIterator;
use Shopware\Core\Framework\DataAbstractionLayer\Search\Criteria;
use Shopware\Core\Framework\DataAbstractionLayer\Search\Filter\{EqualsFilter, OrFilter};
use Shopware\Core\Framework\DataAbstractionLayer\Search\Sorting\FieldSorting;
use Shopware\Core\Framework\DataAbstractionLayer\Search\Aggregation\SumAggregation;
use Shopware\Core\System\SalesChannel\Entity\SalesChannelRepository;
use Shopware\Core\Content\Product\{ProductCollection, ManufacturerCollection, ProductEntity};
class Finder {
    /**
     * @param EntityRepository<ProductCollection> $products
     * @param EntityRepository<ManufacturerCollection> $makers
     * @param EntityRepository<EntityCollection<ProductEntity>> $generic
     * @param SalesChannelRepository<ProductCollection> $shop
     */
    public function __construct(private EntityRepository $products, private EntityRepository $makers, private EntityRepository $generic, private SalesChannelRepository $shop, private EntityRepository $untyped) {}
    public function run($context, bool $flag, Criteria $given): void {
`

// criteriaPath reads the path at the | in the body of a method of Finder.
func criteriaPath(t *testing.T, body string) (FieldPath, bool) {
	t.Helper()
	idx, entities := catalogueWith(t, map[string]string{"file:///vendor/search.php": searchStub})
	marked := finderHead + body + "\n    }\n}\n"
	off := strings.Index(marked, "|")
	src := marked[:off] + marked[off+1:]
	const uri = "file:///plugin/finder.php"
	idx.IndexFile(uri, src)
	pos := textpos.Position{Line: strings.Count(src[:off], "\n"), Character: off - strings.LastIndex(src[:off], "\n") - 1}
	return pathAt(idx, entities, uri, src, pos)
}

func pathAt(idx *symbols.Index, entities *Entities, uri, src string, pos textpos.Position) (FieldPath, bool) {
	ctx := sourcectx.IndexedDocument(idx, uri, src).At(pos)
	arg, ok := ctx.CallArg()
	if !ok {
		return FieldPath{}, false
	}
	return FieldPathArg(resolve.NewEngine(idx).ResolverFor(uri, src), entities, ctx.File, arg)
}

func candidates(p FieldPath) string {
	var names []string
	fields, entities := p.Candidates()
	for _, f := range fields {
		names = append(names, f.Name)
	}
	for _, e := range entities {
		names = append(names, e.Name)
	}
	sort.Strings(names)
	return strings.Join(names, " ")
}

const (
	productAssociations = "children manufacturer media parent"
	makerFields         = "createdAt id link media products updatedAt"
	mediaFields         = "createdAt fileName id updatedAt"
)

// chainOfVariables assigns $v0 to $v1, $v1 to $v2 and so on.
func chainOfVariables(n int) string {
	var out strings.Builder
	for i := range n {
		fmt.Fprintf(&out, "$v%d = $v%d; ", i+1, i)
	}
	return out.String()
}

func TestCriteriaPathCandidates(t *testing.T) {
	const search = "$this->products->search($c, $context);"
	for name, tt := range map[string]struct{ body, want string }{
		"association":               {"$c = new Criteria(); $c->addAssociation('manu|'); " + search, "manufacturer"},
		"any case":                  {"$c = new Criteria(); $c->addAssociation('MANU|'); " + search, "manufacturer"},
		"only associations":         {"$c = new Criteria(); $c->addAssociation('|'); " + search, productAssociations},
		"across two":                {"$c = new Criteria(); $c->addAssociation('manufacturer.media.|'); " + search, ""},
		"fields across two":         {"$c = new Criteria(); $c->addFilter(new EqualsFilter('manufacturer.media.|', 1)); " + search, mediaFields},
		"extensions segment":        {"$c = new Criteria(); $c->addAssociation('extensions.manu|'); " + search, "manufacturer"},
		"half-typed":                {"$c = new Criteria(); " + search + " $c->addAssociation('manu|", "manufacturer"},
		"half-typed filter":         {"$c = new Criteria(); " + search + " $c->addFilter(new EqualsFilter('manufacturer.li|", "link"},
		"list":                      {"$c = new Criteria(); $c->addAssociations(['media', 'manu|']); " + search, "manufacturer"},
		"addFields":                 {"$c = new Criteria(); $c->addFields(['productN|']); " + search, "productNumber"},
		"named":                     {"$c = new Criteria(); $c->addSorting(new FieldSorting(direction: 'x', field: 'productN|')); " + search, "productNumber"},
		"no runtime field":          {"$c = new Criteria(); $c->addSorting(new FieldSorting('cal|')); " + search, ""},
		"aggregation":               {"$c = new Criteria(); $c->addAggregation(new SumAggregation('sum', 'productN|')); " + search, "productNumber"},
		"nested filter":             {"$c = new Criteria(); $c->addFilter(new OrFilter([new EqualsFilter('productN|', 1)])); " + search, "productNumber"},
		"leading entity name":       {"$c = new Criteria(); $c->addFilter(new EqualsFilter('product.productN|', 1)); " + search, "productNumber"},
		"fluent":                    {"$c = (new Criteria())->setTitle('x')->addAssociation('manu|')->addAssociation('media'); " + search, "manufacturer"},
		"inline":                    {"$this->products->search((new Criteria())->addAssociation('manu|'), $context);", "manufacturer"},
		"chain passed":              {"$c = new Criteria(); $this->products->search($c->addAssociation('manu|'), $context);", "manufacturer"},
		"searchIds":                 {"$c = new Criteria(); $c->addAssociation('manu|'); $this->products->searchIds($c, $context);", "manufacturer"},
		"generic collection":        {"$c = new Criteria(); $c->addAssociation('manu|'); $this->generic->search($c, $context);", "manufacturer"},
		"sales channel":             {"$c = new Criteria(); $c->addAssociation('manu|'); $this->shop->search($c, $context);", "manufacturer"},
		"iterator":                  {"$c = new Criteria(); $c->addAssociation('manu|'); new RepositoryIterator($this->products, $context, $c);", "manufacturer"},
		"iterator inline":           {"new RepositoryIterator($this->products, $context, (new Criteria())->addAssociation('manu|'));", "manufacturer"},
		"clone":                     {"$c = new Criteria(); $d = clone $c; $d->addAssociation('manu|'); $this->products->search($d, $context);", "manufacturer"},
		"cloned later":              {"$given->addAssociation('manu|'); $this->products->search(clone $given, $context);", "manufacturer"},
		"in a closure":              {"$c = new Criteria(); $c->addAssociation('manu|'); $context->scope(function ($x) use ($c) { $this->products->search($c, $x); });", "manufacturer"},
		"in an arrow function":      {"$c = new Criteria(); $c->addAssociation('manu|'); $f = fn ($x) => $this->products->search($c, $x);", "manufacturer"},
		"another closure's own":     {"$c = new Criteria(); $c->addAssociation('manu|'); $f = function ($c) { $this->products->search($c, 1); }; $g = fn ($c) => $this->products->search($c, 1);", ""},
		"getAssociation chain":      {"$c = new Criteria(); $c->getAssociation('manufacturer')->addFilter(new EqualsFilter('li|', 1)); " + search, "link"},
		"getAssociation variable":   {"$c = new Criteria(); $m = $c->getAssociation('manufacturer'); $m->getAssociation('media')->addSorting(new FieldSorting('file|')); " + search, "fileName"},
		"getAssociation computed":   {"$c = new Criteria(); $c->getAssociation($x)->addAssociation('manu|'); " + search, ""},
		"a parameter":               {"$given->addAssociation('manu|'); $this->products->search($given, $context);", "manufacturer"},
		"reused before":             {"$c = new Criteria(); $c->addAssociation('|'); " + search + " $c = new Criteria(); $this->makers->search($c, $context);", productAssociations},
		"reused after":              {"$c = new Criteria(); " + search + " $c = new Criteria(); $c->addAssociation('|'); $this->makers->search($c, $context);", "media products"},
		"built in both branches":    {"if ($flag) { $c = new Criteria(); $c->addAssociation('manu|'); } else { $c = new Criteria(); } " + search, "manufacturer"},
		"built and used per branch": {"if ($flag) { $c = new Criteria(); $c->addAssociation('manu|'); " + search + " } else { $c = new Criteria(); $this->makers->search($c, $context); }", "manufacturer"},
		"two repositories":          {"$c = new Criteria(); $c->addAssociation('m|'); " + search + " $this->makers->search($c, $context);", ""},
		"never passed":              {"$c = new Criteria(); $c->addAssociation('manu|');", ""},
		"an untyped repository":     {"$c = new Criteria(); $c->addAssociation('manu|'); $this->untyped->search($c, $context);", ""},
		"a method of its own":       {"$c = new Criteria(); $c->addAssociation('manu|'); $this->load($c, $this->products);", ""},
		"in a property":             {"$this->criteria->addAssociation('manu|');", ""},
		"built by a method":         {"$c = $this->build()->addAssociation('manu|'); " + search + " } private function build(): Criteria { return new Criteria();", ""},
		"in a typed property":       {"$this->kept->addAssociation('manu|'); $this->products->search($this->kept, $context); } private Criteria $kept; function x() {", ""},
		"without parentheses":       {"$c = new Criteria; $c->addAssociation('manu|'); " + search, "manufacturer"},
		"through many variables":    {"$v0 = new Criteria(); " + chainOfVariables(10) + "$v10->addAssociation('manu|'); $this->products->search($v0, $context);", ""},
		"too many searches":         {"$c = new Criteria(); $c->addAssociation('manu|'); " + strings.Repeat(search+"\n", maxCriteriaCalls), ""},
		"entity name alone":         {"$f = new EqualsFilter('product.manufacturer.li|', 1);", "link"},
		"entity names":              {"$f = new EqualsFilter('pro|', 1);", "product product_manufacturer"},
		"no names as association":   {"$given->addAssociation('pro|');", ""},
		"name as association":       {"$given->addAssociation('product.manu|');", "manufacturer"},
		"unknown entity":            {"$f = new EqualsFilter('nothing.manu|', 1);", ""},
		"unknown association":       {"$c = new Criteria(); $c->addAssociation('nothing.m|'); " + search, ""},
		"through a plain field":     {"$c = new Criteria(); $c->addAssociation('price.m|'); " + search, ""},
		"reassigned in a loop":      {"foreach ([1] as $x) { $given = $given->getAssociation('media'); $given->addAssociation('|'); } $this->products->search($given, $context);", ""},
	} {
		t.Run(name, func(t *testing.T) {
			p, ok := criteriaPath(t, tt.body)
			if name == "in a property" {
				if ok {
					t.Error("an untyped receiver was taken for a Criteria")
				}
				return
			}
			if !ok {
				t.Fatal("not a field path")
			}
			if got := candidates(p); got != tt.want {
				t.Errorf("candidates = %q, want %q", got, tt.want)
			}
		})
	}
}

// What only looks like a field path isn't one.
func TestCriteriaPathNeedsItsOwnArgument(t *testing.T) {
	for name, body := range map[string]string{
		"another argument":    "$f = new EqualsFilter('active', '|');",
		"an aggregation name": "$f = new SumAggregation('|', 'x');",
		"another class":       "$f = new ProductEntity('|');",
		"another method":      "$given->setTitle('|');",
		"another receiver":    "$context->addAssociation('|');",
		"a list for a path":   "$given->addAssociation(['|']);",
		"a path for a list":   "$given->addAssociations('|');",
		"a function":          "addAssociation('|');",
		"a static call":       "Criteria::addAssociation('|');",
		"a variable":          "$given->addAssociation($pa|th);",
		"a list for a field":  "$f = new EqualsFilter(['|'], 1);",
		"past the parameters": "$f = new EqualsFilter('a', 1, '|');",
	} {
		if p, ok := criteriaPath(t, body); ok {
			t.Errorf("%s: read as a field path: %+v", name, p)
		}
	}
}

func TestCriteriaPathDefinition(t *testing.T) {
	const search = "$c = new Criteria(); $this->products->search($c, $context); "
	for name, tt := range map[string]struct{ body, uri, at string }{
		"field":             {search + "$c->addFilter(new EqualsFilter('product|Number', 1));", "file:///vendor/product.php", "'productNumber'"},
		"first segment":     {search + "$c->addAssociation('manu|facturer.media');", "file:///vendor/product.php", "'manufacturer'"},
		"last segment":      {search + "$c->addAssociation('manufacturer.me|dia');", "file:///vendor/product.php", "'media'"},
		"runtime field":     {search + "$c->addFields(['calculated|Price']);", "file:///vendor/product.php", "'calculatedPrice'"},
		"entity name":       {search + "$c->addFilter(new EqualsFilter('pro|duct.id', 1));", "file:///vendor/product.php", "ProductDefinition"},
		"entity name alone": {"$f = new EqualsFilter('pro|duct.id', 1);", "file:///vendor/product.php", "ProductDefinition"},
		"unknown":           {search + "$c->addAssociation('noth|ing');", "", ""},
		"extensions":        {search + "$c->addAssociation('exten|sions.media');", "", ""},
		"unknown entity":    {"$given->addAssociation('noth|ing');", "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			p, ok := criteriaPath(t, tt.body)
			if !ok {
				t.Fatal("not a field path")
			}
			uri, rng, found := p.Declaration()
			if found != (tt.uri != "") || uri != tt.uri {
				t.Fatalf("declared at %q, %v, want %q", uri, found, tt.uri)
			}
			if found && !strings.Contains(at(catalogue[uri], Field{Range: rng}), tt.at) {
				t.Errorf("declared at %q, want %q", at(catalogue[uri], Field{Range: rng}), tt.at)
			}
		})
	}
}

// Associations lead back to where they came from: a long path ends.
func TestCriteriaPathCycles(t *testing.T) {
	long := strings.Repeat("manufacturer.products.", 8)
	p, _ := criteriaPath(t, "$f = new EqualsFilter('product."+long+"manu|', 1);")
	if got := candidates(p); got != "manufacturer" {
		t.Errorf("after 16 associations: %q", got)
	}
	p, _ = criteriaPath(t, "$f = new EqualsFilter('product."+strings.Repeat("manufacturer.products.", 20000)+"manu|', 1);")
	if got := candidates(p); got != "" {
		t.Errorf("past the limit: %q", got)
	}
}

// Variables reassigned from each other in branches don't multiply what a
// Criteria can be, and one that can be too many things is unknown.
func TestCriteriaValuesAreBounded(t *testing.T) {
	flow := func(body, variable string) (*criteriaFlow, ast.Expr) {
		idx, entities := catalogueWith(t, map[string]string{"file:///vendor/search.php": searchStub})
		src := finderHead + body + "\n    }\n}\n"
		const uri = "file:///plugin/finder.php"
		idx.IndexFile(uri, src)
		tree, file, _ := idx.IndexedParse(uri, src)
		f := &criteriaFlow{r: resolve.NewEngine(idx).ResolverFor(uri, src), file: file, entities: entities}
		var last ast.Expr
		ast.Walk(tree, func(n ast.Node) bool {
			if v, ok := n.(*ast.Variable); ok && v.Bounds().Text(src) == variable {
				last = v
			}
			return true
		})
		f.read(last)
		return f, last
	}

	// Each search leaves its variable's values for the next ones to build on.
	var chain strings.Builder
	chain.WriteString("$v0 = new Criteria(); ")
	for i := range 18 {
		fmt.Fprintf(&chain, "if ($flag) { $v%d = $v%d; } else { $v%d = $v%d; } $this->products->search($v%d, $context);\n", i+1, i, i+1, i, i+1)
	}
	f, last := flow(chain.String(), "$v18")
	for _, call := range f.calls {
		f.valuesOf(call.criteria, 0)
	}
	if values := f.valuesOf(last, 0); len(values) != 1 {
		t.Errorf("one Criteria through 18 branches is %d values", len(values))
	}

	var branches strings.Builder
	branches.WriteString("$c = new Criteria(); ")
	for _, v := range []string{"$x", "$y", "$z"} {
		fmt.Fprintf(&branches, "%s = new Criteria();\n", v)
		for i := range maxCriteriaValues / 3 {
			fmt.Fprintf(&branches, "if ($context == %d) { %s = new Criteria(); }\n", i, v)
		}
		fmt.Fprintf(&branches, "if ($flag) { $c = %s; }\n", v)
	}
	f, last = flow(branches.String()+"$this->products->search($c, $context);", "$c")
	if values := f.valuesOf(last, 0); len(values) != 0 {
		t.Errorf("a Criteria made in too many places is %d values", len(values))
	}
}

// A path outside a class, in a file's own code, is read too.
func TestCriteriaPathInAFilesOwnCode(t *testing.T) {
	idx, entities := catalogueWith(t, map[string]string{"file:///vendor/search.php": searchStub})
	const src = `<?php
/** @var \Shopware\Core\Framework\DataAbstractionLayer\EntityRepository<\Shopware\Core\Content\Product\ProductCollection> $repo */
$repo = make();
$c = new \Shopware\Core\Framework\DataAbstractionLayer\Search\Criteria();
$c->addAssociation('manu');
$repo->search($c, 1);
`
	idx.IndexFile("file:///x.php", src)
	p, ok := pathAt(idx, entities, "file:///x.php", src, textpos.Position{Line: 4, Character: 24})
	if !ok || candidates(p) != "manufacturer" {
		t.Errorf("candidates = %q, %v", candidates(p), ok)
	}
}
