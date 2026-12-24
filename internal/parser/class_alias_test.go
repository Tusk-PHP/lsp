package parser

import (
	"reflect"
	"testing"

	"github.com/Tusk-PHP/parser/token"
)

func TestFileNodeClassAliases(t *testing.T) {
	file := ParseFile(`<?php
namespace App;
use Lib\Old;
use Lib\Fresh as Shiny;
class_alias('\Lib\Component\Yaml', '\App\Core\Yaml');
\class_alias("Lib\\Component\\Yaml", "Legacy_Yaml");
CLASS_ALIAS(Shiny::class, Old::class);
class_alias(\Lib\Real::class, namespace\Named::class, true);
class_alias(alias: 'Swapped', class: 'Lib\Real');
if (!class_exists('Guarded')) {
    class_alias('Lib\Real', 'Guarded');
}
function boot() { class_alias('Lib\Real', 'InFunction'); }
class K { public static function m() { class_alias('Lib\Real', 'InMethod'); class_alias(self::class, 'OfSelf'); class_alias(static::class, 'OfStatic'); } }
$f = fn() => class_alias('Lib\Real', 'InArrow');
class_alias($class, 'OfVariable');
class_alias("Lib\\$name", 'OfInterpolated');
class_alias('not a name', 'OfNonsense');
class_alias($object::class, 'OfObject');
class_alias(1, 'OfNumber');
class_alias(alias: 'WithoutOriginal');
class_alias('Lib\Real', $alias);
class_alias('Lib\Real', "Old_$name");
class_alias('Lib\Real', 'has space');
class_alias('Lib\Real', self::class);
class_alias('Lib\Real', K::NAME);
class_alias('Lib\Real');
class_alias(...$args);
$o->class_alias('Lib\Real', 'MethodCall');
K::class_alias('Lib\Real', 'StaticCall');
Other\class_alias('Lib\Real', 'QualifiedCall');
`, token.Latest)
	want := []ClassAliasNode{
		{Name: `App\Core\Yaml`, Target: `Lib\Component\Yaml`, Literal: true, StartLine: 4, StartCol: 28},
		{Name: "Legacy_Yaml", Target: `Lib\Component\Yaml`, Literal: true, StartLine: 5, StartCol: 30},
		{Name: `Lib\Old`, Target: `Lib\Fresh`},
		{Name: `App\Named`, Target: `Lib\Real`},
		{Name: "Swapped", Target: `Lib\Real`, Literal: true, StartLine: 8, StartCol: 42},
		{Name: "Guarded", Target: `Lib\Real`, Literal: true, StartLine: 10, StartCol: 21},
		{Name: "InFunction", Target: `Lib\Real`, Literal: true, StartLine: 12, StartCol: 35},
		{Name: "InMethod", Target: `Lib\Real`, Literal: true, StartLine: 13, StartCol: 56},
		{Name: "OfSelf"},
		{Name: "OfStatic"},
		{Name: "InArrow", Target: `Lib\Real`, Literal: true, StartLine: 14, StartCol: 30},
		{Name: "OfVariable"},
		{Name: "OfInterpolated"},
		{Name: "OfNonsense"},
		{Name: "OfObject"},
		{Name: "OfNumber"},
		{Name: "WithoutOriginal"},
	}
	if !reflect.DeepEqual(file.ClassAliases, want) {
		t.Fatalf("class aliases:\n got %+v\nwant %+v", file.ClassAliases, want)
	}
}

func TestFileNodeClassAliasThroughAnImportedFunction(t *testing.T) {
	file := ParseFile(`<?php
namespace App;
use function class_alias as rename_class;
use function App\Helpers\class_alias;
rename_class('A', 'B');
class_alias('A', 'NotPhps');
`, token.Latest)
	if len(file.ClassAliases) != 1 || file.ClassAliases[0].Name != "B" {
		t.Fatalf("a call of PHP's class_alias() under its imported name declares an alias, one of another function doesn't: %+v", file.ClassAliases)
	}
}
