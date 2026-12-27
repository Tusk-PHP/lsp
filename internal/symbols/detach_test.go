package symbols

import (
	"os"
	"reflect"
	"strings"
	"testing"
	"unsafe"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/types"
	"github.com/Tusk-PHP/parser/token"
)

const detachSampleSource = `<?php
namespace App;
use Foo\{Bar, Baz as Qux};
#[Attr(name: 'x')]
/**
 * @template T of object
 * @extends Base<Bar>
 * @phpstan-type Row array{id: int}
 * @phpstan-import-type Line from Qux
 * @property-read int $id
 * @method static self make(string $a)
 */
final class Shop extends Base implements A, B {
    use T1, T2 { T1::run insteadof T2; T2::run as protected walk; }
    public const string NAME = 'shop';
    public private(set) int $total = 0 { get => $this->total; }
    public function __construct(private readonly ?Cart $cart = null, int ...$rest) {}
    /** @return array<string, Bar> */
    public function lines(): array { return new class { public $x = 1; }; }
}
interface I { public function f(int|string $a): static; }
trait T { abstract protected function g(); }
enum Size: string { case Small = 's'; const D = self::Small; }
function helper(callable $c = null): never {}
const TOP = 1;
`

const laravelModelPath = "../../testdata/laravel/vendor/laravel/framework/src/Illuminate/Database/Eloquent/Model.php"

// pointsInto lists the strings under v whose bytes lie in [lo, hi).
func pointsInto(v reflect.Value, lo, hi uintptr, path string, seen map[uintptr]bool, found *[]string) {
	switch v.Kind() {
	case reflect.String:
		// An empty string sliced from the source still points into it and
		// keeps it alive, so it counts too.
		if p := uintptr(unsafe.Pointer(unsafe.StringData(v.String()))); p >= lo && p < hi {
			*found = append(*found, path)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			pointsInto(v.Field(i), lo, hi, path+"."+v.Type().Field(i).Name, seen, found)
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			pointsInto(v.Index(i), lo, hi, path+"[]", seen, found)
		}
	case reflect.Pointer, reflect.Map:
		if v.IsNil() || seen[v.Pointer()] {
			return
		}
		seen[v.Pointer()] = true
		if v.Kind() == reflect.Pointer {
			pointsInto(v.Elem(), lo, hi, path, seen, found)
			return
		}
		for it := v.MapRange(); it.Next(); {
			pointsInto(it.Key(), lo, hi, path+"{key}", seen, found)
			pointsInto(it.Value(), lo, hi, path+"{}", seen, found)
		}
	}
}

func vendorDeclarations(t *testing.T, source string) []*Symbol {
	t.Helper()
	indexed, disk := indexedText{from: SourceVendor}, diskSource{}
	decls, _ := declarationsOf("file:///vendor/a.php", source, parser.ParseFile(source, token.Latest), &indexed, &disk)
	return decls
}

func assertDetached(t *testing.T, source string) []*Symbol {
	t.Helper()
	decls := vendorDeclarations(t, source)
	lo := uintptr(unsafe.Pointer(unsafe.StringData(source)))
	var found []string
	seen := map[uintptr]bool{}
	for _, sym := range decls {
		pointsInto(reflect.ValueOf(sym), lo, lo+uintptr(len(source)), sym.FQN, seen, &found)
	}
	if len(found) > 0 {
		t.Errorf("%d strings still point into the source, first at %s", len(found), found[0])
	}
	return decls
}

func TestDetachLeavesNoStringInTheSource(t *testing.T) {
	t.Run("every declaration kind", func(t *testing.T) {
		assertDetached(t, detachSampleSource)
	})
	t.Run("Eloquent Model", func(t *testing.T) {
		data, err := os.ReadFile(laravelModelPath)
		if err != nil {
			t.Skip("the Laravel fixture's vendor tree isn't installed")
		}
		assertDetached(t, string(data))
	})
}

func TestDetachKeepsEveryValue(t *testing.T) {
	source := strings.Clone(detachSampleSource)
	want := fileDeclarations("file:///vendor/a.php", parser.ParseFile(source, token.Latest))
	got := assertDetached(t, source)
	if !reflect.DeepEqual(got, want) {
		t.Error("detached declarations differ from the parsed ones")
	}
	shop := got[0]
	if shop.TypeAliases() == nil || len(shop.traitRules().aliases) == 0 || len(shop.Supertypes()) == 0 {
		t.Fatalf("the sample should reach maps and unexported fields: %+v", shop)
	}
}

func TestDetachStoresARepeatedStringOnce(t *testing.T) {
	decls := vendorDeclarations(t, "<?php\nclass Bar { function a(Bar $x): Bar {} function b(Bar $y): Bar {} }\n")
	methods := decls[0].Children
	if len(methods) != 2 {
		t.Fatalf("got %d members", len(methods))
	}
	a, b := methods[0].ReturnType.Text(), methods[1].Params[0].Type.Text()
	if a != "Bar" || unsafe.StringData(a) != unsafe.StringData(b) {
		t.Errorf("both mentions of Bar should share one copy: %q %q", a, b)
	}
}

// A shared type isn't detached's to change: other files hold it too.
func TestDetachLeavesSharedTypesAlone(t *testing.T) {
	shared := types.Share("Bar")
	decls := vendorDeclarations(t, "<?php\nclass Bar { public Bar $a; }\n")
	if got := decls[0].Children[0].Type; got != shared {
		t.Errorf("the property holds its own copy of Bar: %p, want %p", got, shared)
	}
}

func TestDetachReachesEveryKindInASymbol(t *testing.T) {
	seen := map[reflect.Type]bool{}
	var walk func(reflect.Type, string)
	walk = func(ty reflect.Type, path string) {
		if seen[ty] || ty == sharedType {
			return
		}
		seen[ty] = true
		switch ty.Kind() {
		case reflect.Interface, reflect.Func, reflect.Chan, reflect.UnsafePointer:
			t.Errorf("%s is a %s, which detach doesn't copy strings out of", path, ty.Kind())
		case reflect.Struct:
			for i := range ty.NumField() {
				walk(ty.Field(i).Type, path+"."+ty.Field(i).Name)
			}
		case reflect.Slice, reflect.Array, reflect.Pointer:
			walk(ty.Elem(), path)
		case reflect.Map:
			walk(ty.Key(), path+"{key}")
			walk(ty.Elem(), path+"{}")
		}
	}
	walk(reflect.TypeOf(Symbol{}), "Symbol")
}

type detachSample struct {
	Count int
	Next  *detachSample
	Empty *detachSample
	Name  string
	Kids  []detachSample
}

func TestDetachFollowsPointersOnce(t *testing.T) {
	root := &detachSample{Name: "root", Kids: []detachSample{{Name: "kid"}, {Count: 1}}}
	root.Next = &detachSample{Name: "next", Next: root}
	d := detacher{seen: map[uintptr]bool{}, offsets: map[string]int{}}
	d.collect(reflect.ValueOf(root))
	var got []string
	for _, s := range d.fields {
		got = append(got, *s)
	}
	if strings.Join(got, ",") != "next,root,kid" {
		t.Errorf("got %v", got)
	}
	if !typeHoldsStrings(reflect.TypeOf(detachSample{})) || typeHoldsStrings(reflect.TypeOf([]int{})) ||
		!typeHoldsStrings(reflect.TypeOf(map[int]string{})) {
		t.Error("a type holds strings when any field, element, key or pointee does")
	}
}

func BenchmarkDetach(b *testing.B) {
	data, err := os.ReadFile(laravelModelPath)
	if err != nil {
		b.Skip("the Laravel fixture's vendor tree isn't installed")
	}
	decls := make([][]*Symbol, b.N)
	for i := range decls {
		decls[i] = fileDeclarations("file:///vendor/Model.php", parser.ParseFile(string(data), token.Latest))
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		detach(decls[i], nil)
	}
}
