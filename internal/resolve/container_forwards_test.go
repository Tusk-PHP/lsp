package resolve

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

const forwarders = `<?php
namespace {
class Box { public function get($id) {} }
class Mailer {}
/** @return Box */ function box() {}
function entry($id) { return box()->get($id); }
function entryAgain($id) { return entry($id); }
/** @return Mailer */ function typed($id) { return entry($id); }
function throughTyped($id) { return typed($id); }
function nowhere($id) { return missing($id); }
function nowhereBox($id) { return missing()->get($id); }
}
namespace App {
function local($id) { return \entry($id); }
function relative($id) { return local($id); }
class Base { public function viaFunction($id) { return local($id); } public function get($id) { return $this->box->get($id); } protected \Box $box; }
class Child extends Base {
    private \Box $own;
    private static \Box $shared;
    private $untyped;
    public function get($id): ?object { return parent::get($id); }
    public function viaSelf($id) { return self::inner($id); }
    public function viaStatic($id) { return static::$shared->get($id); }
    public function viaThis($id = 'mailer') { return $this->own->get($id); }
    private function inner($id) { return $this->own->get($id); }
    public function viaDefault($id) { return $this->viaThis($id); }
    public function viaNullable($id) { return $this->get($id); }
    public function viaClass($id) { return Statics::get($id); }
    public function viaUntyped($id) { return $this->untyped->get($id); }
    public function viaMissing($id) { return $this->nothing->get($id); }
    public function second($a, $id) { return $this->own->get($id); }
    public function viaSecond($id) { return $this->second($id); }
    public function loop($id) { return $this->pool($id); }
    public function pool($id) { return $this->loop($id); }
    /** @return object{name: string} */
    public function shape($id) { return $this->own->get($id); }
    /** @return \Countable&\Traversable */
    public function both($id) { return $this->own->get($id); }
}
class Grandchild extends Child {}
class Statics { private static \Box $box; public static function get($id) { return self::$box->get($id); } }
trait Boxed {
    public function viaTrait($id) { return self::$box->get($id); }
    public function viaParent($id) { return parent::get($id); }
}
class User extends Base { use Boxed; private static \Box $box; }
class Orphan { public function up($id) { return parent::get($id); } }
}
`

func forwardingEngine() *Engine {
	idx := symbols.NewIndex()
	idx.RegisterBuiltins()
	idx.IndexFile("file:///forwarders.php", forwarders)
	e := NewEngine(idx)
	e.ForwardedType = func(owner ResolvedType, name, id string) (ResolvedType, bool) {
		if owner.FQN != "Box" || name != "get" {
			return ResolvedType{}, false
		}
		switch id {
		case "mailer", "Mailer":
			return ResolvedType{FQN: "Mailer"}, true
		case "value":
			return ResolvedType{}, true
		}
		return ResolvedType{}, false
	}
	return e
}

// A call to a function that only hands its argument to the container gives
// what the container gives for it, unless the function declares a type.
func TestForwardedCalls(t *testing.T) {
	e := forwardingEngine()
	for call, want := range map[string]string{
		`\entry('mailer')`:                    "Mailer",
		`\entry(\Mailer::class)`:              "Mailer",
		`\entryAgain('mailer')`:               "Mailer",
		`\throughTyped('mailer')`:             "",
		`\nowhere('mailer')`:                  "",
		`\nowhereBox('mailer')`:               "",
		`relative('mailer')`:                  "Mailer",
		`$child->viaFunction('mailer')`:       "Mailer",
		`\entry('value')`:                     "",
		`\entry('other')`:                     "",
		`\entry()`:                            "",
		`\entry(id: 'mailer')`:                "Mailer",
		`\entry(other: 'mailer')`:             "",
		`\entry(...['mailer'])`:               "",
		`\entry($name)`:                       "",
		`\entry(static::class)`:               "",
		`\entry($object::class)`:              "",
		`\entry(\Mailer::NAME)`:               "",
		`$child->get('mailer')`:               "?Mailer",
		`$child->viaNullable('mailer')`:       "?Mailer",
		`$child->viaSelf('mailer')`:           "Mailer",
		`$child->viaStatic('mailer')`:         "Mailer",
		`$child->viaThis()`:                   "Mailer",
		`$child->viaDefault('mailer')`:        "Mailer",
		`$child->viaClass('mailer')`:          "Mailer",
		`$child->viaUntyped('mailer')`:        "",
		`$child->viaMissing('mailer')`:        "",
		`$child->second('a', 'mailer')`:       "Mailer",
		`$child->second('mailer', 'a')`:       "",
		`$child->viaSecond('mailer')`:         "",
		`$child->loop('mailer')`:              "",
		`$child->shape('mailer')`:             "object{name: string}",
		`$child->both('mailer')`:              `Countable&Traversable`,
		`(new Grandchild)->viaThis('mailer')`: "Mailer",
		`(new Grandchild)->viaSelf('mailer')`: "Mailer",
		`(new User)->viaTrait('mailer')`:      "Mailer",
		`(new User)->viaParent('mailer')`:     "Mailer",
		`(new Orphan)->up('mailer')`:          "",
	} {
		src := "<?php\nnamespace App;\nfunction run(Child $child, $name, $object) {\n    " + call + ";\n}\n"
		file := parser.ParseFile(src, token.Latest)
		body := file.Tree.Stmts[len(file.Tree.Stmts)-1]
		var node ast.Expr
		ast.Walk(body, func(n ast.Node) bool {
			if s, ok := n.(*ast.ExprStmt); ok {
				node = s.Expr
			}
			return node == nil
		})
		if got := e.Resolver().NodeType(file, node).FullString(); got != want {
			t.Errorf("%s = %q, want %q", call, got, want)
		}
	}
	// Without a container, and where a member is read without its call.
	fn := e.Index.Lookup("entry")
	if got := e.Resolver().FunctionTypeForCall(fn, nil, nil); !got.IsEmpty() {
		t.Errorf("without a call = %+v", got)
	}
	e.ForwardedType = nil
	if got := e.Resolver().FunctionTypeForCall(fn, nil, &CallSite{}); !got.IsEmpty() {
		t.Errorf("without a container = %+v", got)
	}
}
