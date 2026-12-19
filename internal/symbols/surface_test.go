package symbols

import (
	"strconv"
	"strings"
	"testing"
)

func TestFileSurfaceFollowsDeclarationsOnly(t *testing.T) {
	const uri = "file:///A.php"
	base := `<?php
namespace App;

/**
 * @template T
 * @phpstan-import-type Row from Rows
 */
abstract class Base implements \Countable { use Shared; }

class Box extends Base
{
    public const SIZE = 3;

    /** @var list<int> */
    public array $items = [];

    /** @return list<int> */
    public function open(int $id, string ...$names): array
    {
        return [$id];
    }
}

function make(int $id = 1): Box { return new Box(); }

trait Shared { public function hello(): void {} }
trait Other { public function hello(): void {} }

/**
 * @extends \ArrayObject<int, Box>
 * @phpstan-type Row array{id: int}
 */
#[\Attribute(\Attribute::TARGET_CLASS)]
final class Rows extends \ArrayObject
{
    use Shared, Other {
        Shared::hello insteadof Other;
        Other::hello as protected greet;
    }

    public string $label { get => 'x'; }
}
`
	surface := func(source string) uint64 {
		idx := NewIndex()
		idx.IndexFile(uri, source)
		return idx.FileSurface(uri)
	}
	want := surface(base)
	if want == 0 {
		t.Fatal("no surface for a file that declares classes")
	}
	same := map[string][2]string{
		"a body":                 {"return [$id];", "return [$id, 2];"},
		"a comment in a body":    {"return [$id];", "// opened\n        return [$id];"},
		"declarations that move": {"namespace App;\n", "namespace App;\n\n\n"},
	}
	for name, edit := range same {
		if got := surface(replaceOnce(t, base, edit[0], edit[1])); got != want {
			t.Errorf("editing %s changed the surface", name)
		}
	}
	differ := map[string][2]string{
		"a parameter type":       {"int $id, string", "string $id, string"},
		"a parameter":            {", string ...$names", ""},
		"a default":              {"int $id = 1", "int $id = 2"},
		"a return type":          {"): Box", "): Base"},
		"a visibility":           {"public function open", "private function open"},
		"a parent":               {"extends Base", "extends \\ArrayObject"},
		"an interface":           {"implements \\Countable", "implements \\Stringable"},
		"a trait":                {"use Shared;", "use Other;"},
		"a PHPDoc type":          {"/** @return list<int> */", "/** @return list<string> */"},
		"a template":             {" * @template T\n", " * @template U\n"},
		"an imported type alias": {"Row from Rows", "Row from Box"},
		"a constant":             {"SIZE = 3", "SIZE = '3'"},
		"a property type":        {"public array $items", "public ?array $items"},
		"a static modifier":      {"public function open", "public static function open"},
		"a function's name":      {"function make", "function build"},
		"a class's name":         {"class Box extends", "class Crate extends"},
	}
	for name, edit := range differ {
		if got := surface(replaceOnce(t, base, edit[0], edit[1])); got == want {
			t.Errorf("editing %s kept the surface", name)
		}
	}
	if got := NewIndex().FileSurface(uri); got != 0 {
		t.Errorf("surface of a file the index doesn't have = %d, want 0", got)
	}
}

func replaceOnce(t *testing.T, s, old, new string) string {
	t.Helper()
	if !strings.Contains(s, old) {
		t.Fatalf("%q isn't in the source", old)
	}
	return strings.Replace(s, old, new, 1)
}

// BenchmarkFileSurface measures the fingerprint an edit works out twice,
// against indexing the same file, for a class of 300 documented methods.
func BenchmarkFileSurface(b *testing.B) {
	var src strings.Builder
	src.WriteString("<?php\nnamespace App;\n\nclass Big extends \\ArrayObject implements \\Countable\n{\n")
	for i := range 300 {
		src.WriteString("    /**\n     * @param list<int> $ids\n     * @return array<string, int>\n     */\n")
		src.WriteString("    public function method" + strconv.Itoa(i) + "(array $ids, ?string $name = null): array\n    {\n        return [];\n    }\n\n")
	}
	src.WriteString("}\n")
	const uri = "file:///Big.php"
	idx := NewIndex()
	idx.IndexFile(uri, src.String())
	b.Run("FileSurface", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			idx.FileSurface(uri)
		}
	})
	// Two texts that differ in a body, as typing makes them.
	texts := [2]string{src.String(), strings.Replace(src.String(), "return [];", "return [1];", 1)}
	b.Run("IndexFile", func(b *testing.B) {
		b.ReportAllocs()
		i := 0
		for b.Loop() {
			idx.IndexFile(uri, texts[i%2])
			i++
		}
	})
}
