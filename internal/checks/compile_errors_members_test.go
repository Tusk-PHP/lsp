package checks

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/parser/token"
)

// The messages are PHP's own, from php -l on 7.4 to 8.6. Two things differ on
// purpose: an enum's backing type is shown as written, and an abstract enum
// method gets PHP 8.5's message on every version, where older ones count the
// methods the enum would have to implement.
var memberCompileErrorCases = []struct {
	src  string
	want []compileErrorFrom
}{
	{`class A { function f(public $x) {} }`, since(token.PHP80, `Cannot declare promoted property outside a constructor`)},
	{`class A { function f(public $x, private $y) {} }`, since(token.PHP80, `Cannot declare promoted property outside a constructor`)},
	{`class A { static function f(public $x) {} }`, since(token.PHP80, `Cannot declare promoted property outside a constructor`)},
	{`trait T { function f(public $x) {} }`, since(token.PHP80, `Cannot declare promoted property outside a constructor`)},
	{`interface I { function f(public $x); }`, since(token.PHP80, `Cannot declare promoted property outside a constructor`)},
	{`abstract class A { abstract function f(public $x); }`, since(token.PHP80, `Cannot declare promoted property outside a constructor`)},
	{`function f(public $x) {}`, since(token.PHP80, `Cannot declare promoted property outside a constructor`)},
	{`function (public $x) {};`, since(token.PHP80, `Cannot declare promoted property outside a constructor`)},
	{`fn(public $x) => 1;`, since(token.PHP80, `Cannot declare promoted property outside a constructor`)},
	{`function f(readonly $x) {}`, since(token.PHP81, `Cannot declare promoted property outside a constructor`)},
	{`function f(int $x { get => 1; }) {}`, since(token.PHP84, `Cannot declare promoted property outside a constructor`)},
	{`class A { function __construct(public ...$x) {} }`, since(token.PHP80, `Cannot declare variadic promoted property`)},
	{`class A { function __construct(public int ...$x) {} }`, since(token.PHP80, `Cannot declare variadic promoted property`)},
	{`enum E { function f(public $x) {} }`, since(token.PHP81, `Cannot declare promoted property outside a constructor`)},
	{`class A { public int $x { set(public $v) {} } }`, since(token.PHP84, `Type of parameter $v of hook A::$x::set must be compatible with property type`)},
	{`interface I { private const X = 1; }`, always(`Access type for interface constant I::X must be public`)},
	{`interface I { protected const X = 1; }`, always(`Access type for interface constant I::X must be public`)},
	{`interface I { private const X = 1, Y = 2; }`, always(`Access type for interface constant I::X must be public`)},
	{`interface I { final const X = 1; }`, []compileErrorFrom{{token.PHP74, token.PHP80, `Cannot use 'final' as constant modifier`}}},
	{`interface I { final private const X = 1; }`, []compileErrorFrom{{token.PHP74, token.PHP80, `Cannot use 'final' as constant modifier`}, {token.PHP81, token.Latest, `Private constant I::X cannot be final as it is not visible to other classes`}}},
	{`class A { final private const X = 1; }`, []compileErrorFrom{{token.PHP74, token.PHP80, `Cannot use 'final' as constant modifier`}, {token.PHP81, token.Latest, `Private constant A::X cannot be final as it is not visible to other classes`}}},
	{`class A { final protected const X = 1; }`, []compileErrorFrom{{token.PHP74, token.PHP80, `Cannot use 'final' as constant modifier`}}},
	{`class A { final const X = 1; }`, []compileErrorFrom{{token.PHP74, token.PHP80, `Cannot use 'final' as constant modifier`}}},
	{`trait T { final private const X = 1; }`, []compileErrorFrom{{token.PHP74, token.PHP81, `Traits cannot have constants`}, {token.PHP82, token.Latest, `Private constant T::X cannot be final as it is not visible to other classes`}}},
	{`enum E { final private const X = 1; }`, since(token.PHP81, `Private constant E::X cannot be final as it is not visible to other classes`)},
	{`interface I { public $x; }`, []compileErrorFrom{{token.PHP74, token.PHP80, `Interfaces may not include member variables`}, {token.PHP81, token.PHP83, `Interfaces may not include properties`}, {token.PHP84, token.Latest, `Interfaces may only include hooked properties`}}},
	{`interface I { public int $x; }`, []compileErrorFrom{{token.PHP74, token.PHP80, `Interfaces may not include member variables`}, {token.PHP81, token.PHP83, `Interfaces may not include properties`}, {token.PHP84, token.Latest, `Interfaces may only include hooked properties`}}},
	{`interface I { public $x, $y; }`, []compileErrorFrom{{token.PHP74, token.PHP80, `Interfaces may not include member variables`}, {token.PHP81, token.PHP83, `Interfaces may not include properties`}, {token.PHP84, token.Latest, `Interfaces may only include hooked properties`}}},
	{`interface I { public static $x; }`, []compileErrorFrom{{token.PHP74, token.PHP80, `Interfaces may not include member variables`}, {token.PHP81, token.PHP83, `Interfaces may not include properties`}, {token.PHP84, token.Latest, `Interfaces may only include hooked properties`}}},
	{`interface I { private $x; }`, []compileErrorFrom{{token.PHP74, token.PHP80, `Interfaces may not include member variables`}, {token.PHP81, token.PHP83, `Interfaces may not include properties`}, {token.PHP84, token.Latest, `Property in interface cannot be protected or private`}}},
	{`interface I { public $x = 1; }`, []compileErrorFrom{{token.PHP74, token.PHP80, `Interfaces may not include member variables`}, {token.PHP81, token.PHP83, `Interfaces may not include properties`}, {token.PHP84, token.Latest, `Interfaces may only include hooked properties`}}},
	{`interface I { protected $x { get; } }`, since(token.PHP84, `Property in interface cannot be protected or private`)},
	{`interface I { private $x { get; } }`, since(token.PHP84, `Property in interface cannot be protected or private`)},
	{`interface I { final public $x { get; } }`, since(token.PHP84, `Property in interface cannot be final`)},
	{`interface I { public $x { get => 1; } }`, since(token.PHP84, `Abstract property hook cannot have body`)},
	{`interface I { public $x { get; set {} } }`, since(token.PHP84, `Abstract property hook cannot have body`)},
	{`interface I { abstract public $x { get; } }`, since(token.PHP84, `Property in interface cannot be explicitly abstract. All interface members are implicitly abstract`)},
	{`interface I { public static $x { get; } }`, since(token.PHP84, `Cannot declare hooks for static property`)},
	{`interface I { public $x { final get; } }`, since(token.PHP84, `Property hook cannot be both abstract and final`)},
	{`enum E { abstract function f(); }`, []compileErrorFrom{{token.PHP81, token.Latest, `Enum method E::f() must not be abstract`}}},
	{`enum E: int { case A = 1; abstract function f(); }`, []compileErrorFrom{{token.PHP81, token.Latest, `Enum method E::f() must not be abstract`}}},
	{`enum E: float { case B = 1.5; }`, since(token.PHP81, `Enum backing type must be int or string, float given`)},
	{`enum E: int|string { case B = 1; }`, since(token.PHP81, `Enum backing type must be int or string, int|string given`)},
	{`enum E: ?int { case B = 1; }`, since(token.PHP81, `Enum backing type must be int or string, ?int given`)},
	{`enum E: self { case B = 1; }`, since(token.PHP81, `Enum backing type must be int or string, self given`)},
	{`enum E: bool {}`, since(token.PHP81, `Enum backing type must be int or string, bool given`)},
	{`enum E: Foo { }`, since(token.PHP81, `Enum backing type must be int or string, Foo given`)},
	{`namespace N; enum E: Foo { }`, since(token.PHP81, `Enum backing type must be int or string, Foo given`)},
	{`enum E: \Foo\Bar { }`, since(token.PHP81, `Enum backing type must be int or string, Foo\Bar given`)},
	{`enum E: array { }`, since(token.PHP81, `Enum backing type must be int or string, array given`)},
	{`enum E: mixed { }`, since(token.PHP81, `Enum backing type must be int or string, mixed given`)},
	{`enum E: void { }`, since(token.PHP81, `Enum backing type must be int or string, void given`)},
	{`class A { public $x { get; } }`, since(token.PHP84, `Non-abstract property hook must have a body`)},
	{`class A { public int $x { set; } }`, since(token.PHP84, `Non-abstract property hook must have a body`)},
	{`class A { public int $x { get; set; } }`, []compileErrorFrom{
		{token.PHP84, token.Latest, `Non-abstract property hook must have a body`},
		{token.PHP84, token.Latest, `Non-abstract property hook must have a body`},
	}},
	{`class A { public int $x { get => 1; set; } }`, since(token.PHP84, `Non-abstract property hook must have a body`)},
	{`abstract class A { public $x { get; } }`, since(token.PHP84, `Non-abstract property hook must have a body`)},
	{`abstract class A { abstract public $x { get => 1; } }`, since(token.PHP84, `Abstract property A::$x must specify at least one abstract hook`)},
	{`abstract class A { abstract public $x { get => 1; set {} } }`, since(token.PHP84, `Abstract property A::$x must specify at least one abstract hook`)},
	{`abstract class A { abstract private $x { get; } }`, since(token.PHP84, `Property hook cannot be both abstract and private`)},
	{`abstract class A { abstract private $x { get => 1; } }`, since(token.PHP84, `Abstract property A::$x must specify at least one abstract hook`)},
	{`class A { abstract public $x { get => 1; } }`, since(token.PHP84, `Abstract property A::$x must specify at least one abstract hook`)},
	{`trait T { abstract private $x { get; } }`, since(token.PHP84, `Property hook cannot be both abstract and private`)},
	{`trait T { public $x { get; } }`, since(token.PHP84, `Non-abstract property hook must have a body`)},
	{`new class { public $x { get; } };`, since(token.PHP84, `Non-abstract property hook must have a body`)},
	{`class A { function __construct(public $x { get; }) {} }`, since(token.PHP84, `Non-abstract property hook must have a body`)},
	{`abstract class A { function __construct(public $x { get; }) {} }`, since(token.PHP84, `Non-abstract property hook must have a body`)},
	{`class A { abstract public int $x; }`, []compileErrorFrom{{token.PHP74, token.PHP82, `Properties cannot be declared abstract`}, {token.PHP84, token.Latest, `Only hooked properties may be declared abstract`}}},
	{`abstract class A { abstract public int $x; }`, []compileErrorFrom{{token.PHP74, token.PHP82, `Properties cannot be declared abstract`}, {token.PHP84, token.Latest, `Only hooked properties may be declared abstract`}}},
	{`abstract class A { abstract int $x; }`, []compileErrorFrom{{token.PHP74, token.PHP82, `Properties cannot be declared abstract`}, {token.PHP84, token.Latest, `Only hooked properties may be declared abstract`}}},
	{`abstract class A { abstract $x; }`, []compileErrorFrom{{token.PHP74, token.PHP82, `Properties cannot be declared abstract`}, {token.PHP84, token.Latest, `Only hooked properties may be declared abstract`}}},
	{`trait T { abstract public $x; }`, []compileErrorFrom{{token.PHP74, token.PHP82, `Properties cannot be declared abstract`}, {token.PHP84, token.Latest, `Only hooked properties may be declared abstract`}}},
	{`class A { public $x { } }`, since(token.PHP84, `Property hook list must not be empty`)},
	{`class A { public int $x { } }`, since(token.PHP84, `Property hook list must not be empty`)},
	{`interface I { public $x { } }`, since(token.PHP84, `Property hook list must not be empty`)},
	{`abstract class A { abstract public $x { } }`, since(token.PHP84, `Property hook list must not be empty`)},
	{`class A { function __construct(public $x { }) {} }`, since(token.PHP84, `Property hook list must not be empty`)},
	{`class A { public static $x { } }`, since(token.PHP84, `Property hook list must not be empty`)},
	{`class A { public readonly int $x { } }`, since(token.PHP84, `Hooked properties cannot be readonly`)},
	{`class A { public $x { get() => 1; } }`, since(token.PHP84, `get hook of property A::$x must not have a parameter list`)},
	{`class A { public $x { get($v) => 1; } }`, since(token.PHP84, `get hook of property A::$x must not have a parameter list`)},
	{`class A { public $x { GET($v) => 1; } }`, since(token.PHP84, `get hook of property A::$x must not have a parameter list`)},
	{`interface I { public $x { get(); } }`, since(token.PHP84, `get hook of property I::$x must not have a parameter list`)},
	{`class A { public $x { set() {} } }`, since(token.PHP84, `set hook of property A::$x must accept exactly one parameters`)},
	{`class A { public $x { set($a, $b) {} } }`, since(token.PHP84, `set hook of property A::$x must accept exactly one parameters`)},
	{`class A { public $x { SET($a, $b) {} } }`, since(token.PHP84, `SET hook of property A::$x must accept exactly one parameters`)},
	{`class A { public $x { set(&$v) {} } }`, since(token.PHP84, `Parameter $v of set hook A::$x must not be pass-by-reference`)},
	{`class A { public $x { set(...$v) {} } }`, since(token.PHP84, `Parameter $v of set hook A::$x must not be variadic`)},
	{`class A { public $x { set($v = 1) {} } }`, since(token.PHP84, `Parameter $v of set hook A::$x must not have a default value`)},
	{`class A { public int $x { set($v) {} } }`, since(token.PHP84, `Type of parameter $v of hook A::$x::set must be compatible with property type`)},
	{`class A { public $x { set(int $v) {} } }`, since(token.PHP84, `Type of parameter $v of hook A::$x::set must be compatible with property type`)},
	{`class A { public $x { set(mixed $v) {} } }`, since(token.PHP84, `Type of parameter $v of hook A::$x::set must be compatible with property type`)},
	{`class A { public int $x { set(int &$v) {} } }`, since(token.PHP84, `Parameter $v of set hook A::$x must not be pass-by-reference`)},
	{`class A { public int $x { set(int ...$v) {} } }`, since(token.PHP84, `Parameter $v of set hook A::$x must not be variadic`)},
	{`class A { public int $x { set(int $v = 1) {} } }`, since(token.PHP84, `Parameter $v of set hook A::$x must not have a default value`)},
	{`class A { public int $x { set(int $a, int $b) {} } }`, since(token.PHP84, `set hook of property A::$x must accept exactly one parameters`)},
	{`class A { public $x { foo($a) {} } }`, since(token.PHP84, `Unknown hook "foo" for property A::$x, expected "get" or "set"`)},
	{`new class { public $x { get($v) => 1; } };`, since(token.PHP84, `get hook of property class@anonymous::$x must not have a parameter list`)},
	{`class A { function __construct(public $x { set() {} }) {} }`, since(token.PHP84, `set hook of property A::$x must accept exactly one parameters`)},
	{`class A { private $x { final get => 1; } }`, since(token.PHP84, `Property hook cannot be both final and private`)},
	{`class A { final private $x = 1; }`, []compileErrorFrom{{token.PHP74, token.PHP80, `Cannot declare property A::$x final, the final modifier is allowed only for methods and classes`}, {token.PHP81, token.PHP82, `Cannot declare property A::$x final, the final modifier is allowed only for methods, classes, and class constants`}, {token.PHP84, token.Latest, `Property cannot be both final and private`}}},
	{`class A { final private int $x { get => 1; } }`, since(token.PHP84, `Property cannot be both final and private`)},
	{`class A { final public $x = 1; }`, []compileErrorFrom{{token.PHP74, token.PHP80, `Cannot declare property A::$x final, the final modifier is allowed only for methods and classes`}, {token.PHP81, token.PHP82, `Cannot declare property A::$x final, the final modifier is allowed only for methods, classes, and class constants`}}},
	{`class A { final protected $x; }`, []compileErrorFrom{{token.PHP74, token.PHP80, `Cannot declare property A::$x final, the final modifier is allowed only for methods and classes`}, {token.PHP81, token.PHP82, `Cannot declare property A::$x final, the final modifier is allowed only for methods, classes, and class constants`}}},
	{`class A { final $x; }`, []compileErrorFrom{{token.PHP74, token.PHP80, `Cannot declare property A::$x final, the final modifier is allowed only for methods and classes`}, {token.PHP81, token.PHP82, `Cannot declare property A::$x final, the final modifier is allowed only for methods, classes, and class constants`}}},
	{`class A { final static private $x; }`, []compileErrorFrom{{token.PHP74, token.PHP80, `Cannot declare property A::$x final, the final modifier is allowed only for methods and classes`}, {token.PHP81, token.PHP82, `Cannot declare property A::$x final, the final modifier is allowed only for methods, classes, and class constants`}, {token.PHP84, token.Latest, `Property cannot be both final and private`}}},
	{`trait T { final private $x; }`, []compileErrorFrom{{token.PHP74, token.PHP80, `Cannot declare property T::$x final, the final modifier is allowed only for methods and classes`}, {token.PHP81, token.PHP82, `Cannot declare property T::$x final, the final modifier is allowed only for methods, classes, and class constants`}, {token.PHP84, token.Latest, `Property cannot be both final and private`}}},
	{`interface I { static public $x { get; } }`, since(token.PHP84, `Cannot declare hooks for static property`)},
	{`class A { public mixed $x { set($v) {} } }`, since(token.PHP84, `Type of parameter $v of hook A::$x::set must be compatible with property type`)},
	{`class A { public int $x { set(public int $v) {} } }`, since(token.PHP84, `Cannot declare promoted property outside a constructor`)},
	{`class A { function __construct(public int $x { set($v) {} }) {} }`, since(token.PHP84, `Type of parameter $v of hook A::$x::set must be compatible with property type`)},
	{`class A { function __construct(int $x { }) {} }`, since(token.PHP84, `Property hook list must not be empty`)},
	{`class A { function __construct(int $x { get; }) {} }`, since(token.PHP84, `Non-abstract property hook must have a body`)},
	{`class A { function __construct(public $x = 1 { get; }) {} }`, since(token.PHP84, `Non-abstract property hook must have a body`)},
	{`class A { function __construct(public $x = 1 { }) {} }`, since(token.PHP84, `Property hook list must not be empty`)},
	{`abstract class A { abstract public $x { final get; } }`, since(token.PHP84, `Property hook cannot be both abstract and final`)},
	{`abstract class A { abstract public $x { get($v); } }`, since(token.PHP84, `get hook of property A::$x must not have a parameter list`)},
	{`abstract class A { abstract public int $x { set($v); } }`, since(token.PHP84, `Type of parameter $v of hook A::$x::set must be compatible with property type`)},
	{`abstract class A { abstract private $x { get => 1; set; } }`, since(token.PHP84, `Property hook cannot be both abstract and private`)},
	{`abstract class A { abstract public $x { foo; } }`, since(token.PHP84, `Unknown hook "foo" for property A::$x, expected "get" or "set"`)},
	{`class A { public $x { foo; } }`, since(token.PHP84, `Non-abstract property hook must have a body`)},
	{`interface I { public $x { foo; } }`, since(token.PHP84, `Unknown hook "foo" for property I::$x, expected "get" or "set"`)},
	{`interface I { public int $x { set($v); } }`, since(token.PHP84, `Type of parameter $v of hook I::$x::set must be compatible with property type`)},
	{`interface I { public $x { get; get; } }`, since(token.PHP84, `Cannot redeclare property hook "get"`)},
	{`class A { public $x { get => 1; get; } }`, since(token.PHP84, `Non-abstract property hook must have a body`)},
	{`class A { private $x { final get; } }`, since(token.PHP84, `Property hook cannot be both final and private`)},
	{`class A { private $x { final get($v) => 1; } }`, since(token.PHP84, `Property hook cannot be both final and private`)},
	{`class A { public $x { get/*c*/() => 1; } }`, since(token.PHP84, `get hook of property A::$x must not have a parameter list`)},
	{`class A { final private $x { } }`, since(token.PHP84, `Property cannot be both final and private`)},
	{`class A { abstract public $x, $y; }`, []compileErrorFrom{{token.PHP74, token.PHP82, `Properties cannot be declared abstract`}, {token.PHP84, token.Latest, `Only hooked properties may be declared abstract`}}},
	{`interface I { private $x, $y; }`, []compileErrorFrom{{token.PHP74, token.PHP80, `Interfaces may not include member variables`}, {token.PHP81, token.PHP83, `Interfaces may not include properties`}, {token.PHP84, token.Latest, `Property in interface cannot be protected or private`}}},
	{`interface I { abstract $x; }`, []compileErrorFrom{{token.PHP74, token.PHP80, `Interfaces may not include member variables`}, {token.PHP81, token.PHP82, `Interfaces may not include properties`}, {token.PHP84, token.Latest, `Property in interface cannot be explicitly abstract. All interface members are implicitly abstract`}}},
	{`interface I { final $x; }`, []compileErrorFrom{{token.PHP74, token.PHP80, `Interfaces may not include member variables`}, {token.PHP81, token.PHP82, `Interfaces may not include properties`}, {token.PHP84, token.Latest, `Property in interface cannot be final`}}},
	{`interface I { public readonly $x { get; } }`, since(token.PHP84, `Readonly property I::$x must have type`)},
	{`enum E { abstract function f() {} }`, []compileErrorFrom{{token.PHP81, token.Latest, `Enum method E::f() must not be abstract`}}},
	{`enum E { abstract private function f(); }`, []compileErrorFrom{{token.PHP81, token.Latest, `Enum method E::f() must not be abstract`}}},
	{`enum E { abstract function f(); abstract function g(); }`, []compileErrorFrom{{token.PHP81, token.Latest, `Enum method E::f() must not be abstract`}, {token.PHP81, token.Latest, `Enum method E::g() must not be abstract`}}},
	{`enum E: ?string { }`, since(token.PHP81, `Enum backing type must be int or string, ?string given`)},
	{`enum E: int { case A; }`, since(token.PHP81, `Case A of backed enum E must have a value`)},
	{`enum E: static { }`, since(token.PHP81, `Enum backing type must be int or string, static given`)},
	{`interface I { private const X = 1; protected const Y = 2; }`, []compileErrorFrom{{token.PHP74, token.Latest, `Access type for interface constant I::X must be public`}, {token.PHP74, token.Latest, `Access type for interface constant I::Y must be public`}}},
	{`class A { final private const X = 1, Y = 2; }`, []compileErrorFrom{{token.PHP74, token.PHP80, `Cannot use 'final' as constant modifier`}, {token.PHP81, token.Latest, `Private constant A::X cannot be final as it is not visible to other classes`}}},
	{`abstract class A { abstract function __construct(public ...$x); }`, since(token.PHP80, `Cannot declare promoted property in an abstract constructor`)},
	{`class A { function f(public ...$x) {} }`, since(token.PHP80, `Cannot declare promoted property outside a constructor`)},
	{`class A { function f($a, public $x, public $y) {} }`, since(token.PHP80, `Cannot declare promoted property outside a constructor`)},
	{`class A { function __construct(public $x) { $f = fn(public $y) => 1; } }`, since(token.PHP80, `Cannot declare promoted property outside a constructor`)},
	{`function __construct(public $x) {}`, since(token.PHP80, `Cannot declare promoted property outside a constructor`)},
	{`class A { function g() { function __construct(public $x) {} } }`, since(token.PHP80, `Cannot declare promoted property outside a constructor`)},
	{`class A { function __destruct(private $x) {} }`, []compileErrorFrom{
		{token.PHP80, token.Latest, `Method A::__destruct() cannot take arguments`},
		{token.PHP80, token.Latest, `Cannot declare promoted property outside a constructor`},
	}},
	{`trait T { public $x { set($a, $b) {} } }`, since(token.PHP84, `set hook of property T::$x must accept exactly one parameters`)},
	{`class A { protected(set) int $x { get => 1; set($v) {} } }`, since(token.PHP84, `Type of parameter $v of hook A::$x::set must be compatible with property type`)},
	{`class A { public static int $x { get($v) => 1; } }`, since(token.PHP84, `Cannot declare hooks for static property`)},
	{`trait T { const X = 1; }`, []compileErrorFrom{{token.PHP74, token.PHP81, `Traits cannot have constants`}}},
	{`trait T { const X = 1, Y = 2; }`, []compileErrorFrom{{token.PHP74, token.PHP81, `Traits cannot have constants`}}},

	// PHP compiles these.
	{`trait T { function __construct(public $x) {} }`, nil},
	{`new class(1) { function __construct(public $x) {} };`, nil},
	{`class A { function __CONSTRUCT(public $x) {} }`, nil},
	{`interface I { public const X = 1; }`, nil},
	{`interface I { public $x { get; } }`, nil},
	{`interface I { public protected(set) int $x { get; set; } }`, nil},
	{`enum E: INT { case A = 1; }`, nil},
	{`enum E: string { case A = "a"; }`, nil},
	{`abstract class A { abstract public $x { get; } }`, nil},
	{`abstract class A { abstract public $x { get; set; } }`, nil},
	{`abstract class A { abstract public $x { get => 1; set; } }`, nil},
	{`abstract class A { abstract protected $x { get; } }`, nil},
	{`trait T { abstract public $x { get; } }`, nil},
	{`class A { function __construct(public int $x { get => 1; }) {} }`, nil},
	{`class A { public $x { set($v) {} } }`, nil},
	{`class A { public int $x { set(int $v) {} } }`, nil},
	{`class A { public int $x { set {} } }`, nil},
	{`class A { public $x { &set {} } }`, nil},
	{`class A { public $x { &get => $this->y; } }`, nil},
	{`class A { public $x { final get => 1; } }`, nil},
	{`class A { final private(set) int $x; }`, nil},
	{`class A { public int $x = 1 { get => $this->x; } }`, nil},
	{`class A { public mixed $x { set(mixed $v) {} } }`, nil},
	{`class A { public int $x { set(int|string $v) {} } }`, nil},
	{`class A { function __construct(int $x { get => 1; }) {} }`, nil},
	{`abstract class A { abstract public $x { final get => 1; set; } }`, nil},
	{`interface I { public $x { set($v); } }`, nil},
	{`interface I { public $x { &get; } }`, nil},
	{`class A { public $x { get => foo(); } }`, nil},
	{`class A { public $x { get { return (1); } } }`, nil},
	{`enum E { use T; function f() {} }`, nil},
	{`class A { function __construct($a, public $b, protected ?int $c = null) {} }`, nil},
	{`abstract class A { abstract function __construct($x); }`, nil},
	{`interface I { public $x { set; } }`, nil},
	{`class A { public ?int $x { set(?int $v) {} } }`, nil},
	{`class A { public $x { get => 1; set($v) => $v; } public $y { get { return 1; } } }`, nil},
	{`interface I { public string $x { get; set; } const A = 1; public function __construct($x); }`, nil},
	{`interface I { const X = 1; }`, nil},
}

func TestCompileErrorsInMembersAndHooks(t *testing.T) {
	for _, tc := range memberCompileErrorCases {
		t.Run(tc.src, func(t *testing.T) { expectCompileErrors(t, tc.src, tc.want) })
	}
}

func TestEachPropertyHookIsItsOwnFunction(t *testing.T) {
	for _, src := range []string{
		`class A { public $x { get { static $a; return $a; } set { static $a; } } public $y { get { static $a; return $a; } } }`,
		`class A { public $x { get { a: return 1; } set { a: ; goto a; } } }`,
	} {
		expectCompileErrors(t, src, nil)
	}
	expectCompileErrors(t, `class A { public $x { get { goto a; } set { a: ; } } }`, since(token.PHP84, "'goto' to undefined label 'a'"))
}

func TestMemberErrorsArePlacedOnTheMember(t *testing.T) {
	src := "<?php\nclass A {\n    public $a { get; }\n    public $b { }\n    public $c { set($v, $w) {} }\n    function f($x, public $y) {}\n}\nenum E: float {}\n"
	got := (&CompileErrorRule{}).Check(parser.ParseFile(src, token.PHP84), src, nil)
	want := map[string][3]int{
		"Non-abstract property hook must have a body":                   {2, 16, 19},
		"Property hook list must not be empty":                          {3, 11, 13},
		"set hook of property A::$c must accept exactly one parameters": {4, 16, 19},
		"Cannot declare promoted property outside a constructor":        {5, 19, 28},
		"Enum backing type must be int or string, float given":          {7, 8, 13},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for _, f := range got {
		if at := [3]int{f.StartLine, f.StartCol, f.EndCol}; at != want[f.Message] {
			t.Errorf("%q at %v, want %v", f.Message, at, want[f.Message])
		}
	}
}
