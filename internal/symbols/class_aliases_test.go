package symbols

import (
	"slices"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/textpos"
)

func aliasIndex(files ...string) *Index {
	idx := NewIndex()
	for i, source := range files {
		idx.IndexFile("file:///"+string(rune('a'+i))+".php", "<?php\n"+source)
	}
	return idx
}

const (
	yamlClass = "namespace Lib;\nclass Base { function base() {} }\nclass Yaml extends Base { const SIZE = 1; public $depth; static function dump(): string { return ''; } }\n"
	yamlAlias = `class_alias('\Lib\Yaml', '\Core\Yaml');`
)

func aliasedFQN(sym *Symbol) string {
	if sym == nil {
		return ""
	}
	return sym.FQN
}

func sortedFQNsOf(syms []*Symbol) []string {
	var out []string
	for _, sym := range syms {
		out = append(out, sym.FQN)
	}
	slices.Sort(out)
	return out
}

func TestLookupThroughAClassAlias(t *testing.T) {
	for name, idx := range map[string]*Index{
		"class first": aliasIndex(yamlClass, yamlAlias),
		"alias first": aliasIndex(yamlAlias, yamlClass),
	} {
		for asked, want := range map[string]string{
			`Core\Yaml`:         `Lib\Yaml`,
			`Core\Yaml::dump`:   `Lib\Yaml::dump`,
			`Core\Yaml::$depth`: `Lib\Yaml::$depth`,
			`Core\Yaml::nope`:   "",
			`core\yaml`:         "",
			`Core\Other`:        "",
			`Lib\Yaml`:          `Lib\Yaml`,
		} {
			if got := aliasedFQN(idx.Lookup(asked)); got != want {
				t.Errorf("%s: Lookup(%s) = %q, want %q", name, asked, got, want)
			}
		}
		if got := aliasedFQN(idx.LookupFold(`CORE\yaml`, (*Symbol).IsClassLike)); got != `Lib\Yaml` {
			t.Errorf("%s: PHP finds an alias ignoring case, got %q", name, got)
		}
		if got := idx.LookupFold(`Core\Yaml`, func(s *Symbol) bool { return s.Kind == KindFunction }); got != nil {
			t.Errorf("%s: an alias is no function, got %+v", name, got)
		}
		if got := sortedFQNsOf(idx.Definitions(`Core\Yaml`)); !slices.Equal(got, []string{`Lib\Yaml`}) {
			t.Errorf("%s: Definitions = %v", name, got)
		}
		if got := idx.ClassName(`Core\Yaml`); got != `Lib\Yaml` {
			t.Errorf("%s: ClassName = %q", name, got)
		}
		if !idx.IsClassAlias(`core\YAML`) || idx.IsClassAlias(`Lib\Yaml`) {
			t.Errorf("%s: only Core\\Yaml is an alias", name)
		}
	}
}

func TestMembersAndSupertypesThroughAClassAlias(t *testing.T) {
	idx := aliasIndex(yamlClass, yamlAlias, `namespace App;
class Mine extends \Core\Yaml {}
class Below extends Mine { function dump() {} function base() {} }
`)
	if got := sortedFQNsOf(idx.GetClassMembers(`Core\Yaml`)); !slices.Equal(got, []string{`Lib\Base::base`, `Lib\Yaml::$depth`, `Lib\Yaml::SIZE`, `Lib\Yaml::dump`}) {
		t.Errorf("members of the alias are the class's: %v", got)
	}
	if got := sortedFQNsOf(idx.ClassMembersNamed(`App\Mine`, "dump")); !slices.Equal(got, []string{`Lib\Yaml::dump`}) {
		t.Errorf("a class that extends the alias inherits the class's members: %v", got)
	}
	for _, pair := range [][2]string{
		{`Core\Yaml`, `Lib\Yaml`}, {`Lib\Yaml`, `Core\Yaml`}, {`Core\Yaml`, `Lib\Base`}, {`App\Mine`, `Lib\Yaml`},
		{`App\Mine`, `Core\Yaml`}, {`App\Mine`, `Lib\Base`}, {`App\Below`, `core\yaml`},
	} {
		if !idx.IsSubtypeOf(pair[0], pair[1]) {
			t.Errorf("%s is a %s", pair[0], pair[1])
		}
	}
	if idx.IsSubtypeOf(`Lib\Base`, `Core\Yaml`) {
		t.Error("the class's parent isn't the alias")
	}
	if got := idx.GetInheritanceChain(`App\Below`); !slices.Equal(got, []string{`App\Mine`, `Lib\Yaml`, `Lib\Base`}) {
		t.Errorf("inheritance chain: %v", got)
	}
	if got := idx.DirectSupertypes(`App\Mine`); !slices.Equal(got, []string{`Lib\Yaml`}) {
		t.Errorf("supertypes: %v", got)
	}
	if overrides, known := idx.OverridesInherited(`App\Below`, "dump"); !overrides || !known {
		t.Errorf("Below::dump overrides the class's through the alias: %v, %v", overrides, known)
	}
	if got := sortedFQNsOf(idx.MemberFamily(idx.Lookup(`Lib\Yaml::dump`))); !slices.Equal(got, []string{`App\Below::dump`, `Lib\Yaml::dump`}) {
		t.Errorf("family: %v", got)
	}
	if got := aliasedFQN(idx.Prototype(`App\Below`, idx.Lookup(`App\Below::base`))); got != `Lib\Base::base` {
		t.Errorf("prototype: %q", got)
	}
}

func TestSubtypesBelowAClassAlias(t *testing.T) {
	idx := aliasIndex(`namespace Lib;
interface Shape {}
trait Loud { function shout() {} }
class Root {}
class_alias(Shape::class, 'OldShape');
class_alias(Loud::class, 'OldLoud');
class_alias(Root::class, 'OldRoot');
class_alias('OldRoot', 'OlderRoot');
`, `
interface Round extends OldShape {}
class Ball implements Round { use OldLoud; }
class Box implements OldShape {}
class Child extends OlderRoot {}
class Grandchild extends Child {}
`)
	for _, name := range []string{`Lib\Root`, "OldRoot", "OlderRoot"} {
		if got := idx.Subclasses(name); !slices.Equal(got, []string{"Child", "Grandchild"}) {
			t.Errorf("Subclasses(%s) = %v", name, got)
		}
		if got := sortedFQNsOf(idx.GetDescendants(name)); !slices.Equal(got, []string{"Child", "Grandchild"}) {
			t.Errorf("GetDescendants(%s) = %v", name, got)
		}
		if got := idx.Implementations(name); !slices.Equal(got, []string{"Child", "Grandchild"}) {
			t.Errorf("Implementations(%s) = %v", name, got)
		}
		if got := idx.DirectSubtypes(name); !slices.Equal(got, []string{"Child"}) {
			t.Errorf("DirectSubtypes(%s) = %v", name, got)
		}
	}
	for _, name := range []string{`Lib\Shape`, "OldShape"} {
		if got := sortedFQNsOf(idx.GetImplementors(name)); !slices.Equal(got, []string{"Ball", "Box"}) {
			t.Errorf("GetImplementors(%s) = %v", name, got)
		}
	}
	for _, name := range []string{`Lib\Loud`, "OldLoud"} {
		if got := sortedFQNsOf(idx.TraitUsers(name)); !slices.Equal(got, []string{"Ball"}) {
			t.Errorf("TraitUsers(%s) = %v", name, got)
		}
	}
	if got := sortedFQNsOf(idx.TraitMembers("Ball")); !slices.Equal(got, []string{`Lib\Loud::shout`}) {
		t.Errorf("trait members: %v", got)
	}
}

func TestClassAliasesThatEndNowhere(t *testing.T) {
	idx := aliasIndex(`
class_alias('One', 'Two');
class_alias('Two', 'One');
class_alias('Self', 'Self');
class_alias('Missing', 'OfMissing');
class_alias($name, 'OfVariable');
class Child extends Two {}
`)
	for _, name := range []string{"One", "Two", "Self", "OfMissing", "OfVariable"} {
		if sym := idx.Lookup(name); sym != nil {
			t.Errorf("%s stands for no known class, got %s", name, sym.FQN)
		}
		if !idx.IsClassAlias(name) {
			t.Errorf("%s is a known name", name)
		}
		if got := idx.ClassName(name); got != name {
			t.Errorf("ClassName(%s) = %s", name, got)
		}
	}
	if got := idx.Subclasses("Two"); !slices.Equal(got, []string{"Child"}) {
		t.Errorf("Subclasses(Two) = %v", got)
	}
	if idx.IsSubtypeOf("Child", "Self") || !idx.IsSubtypeOf("Child", "Two") {
		t.Error("Child is a Two, and nothing else")
	}
}

func TestADeclaredClassWinsOverAnAlias(t *testing.T) {
	idx := aliasIndex(yamlClass, `namespace Core; class Yaml {}`, yamlAlias, `class Mine extends \Core\Yaml {}`)
	if got := aliasedFQN(idx.Lookup(`Core\Yaml`)); got != `Core\Yaml` {
		t.Errorf("Lookup = %q", got)
	}
	if got := aliasedFQN(idx.LookupFold(`core\yaml`, nil)); got != `Core\Yaml` {
		t.Errorf("LookupFold = %q", got)
	}
	if idx.IsSubtypeOf("Mine", `Lib\Yaml`) || len(idx.Subclasses(`Lib\Yaml`)) != 0 || idx.IsClassAlias(`Core\Yaml`) {
		t.Error("the alias has no say while the class is declared")
	}
	idx.RemoveFile("file:///b.php")
	if got := aliasedFQN(idx.Lookup(`Core\Yaml`)); got != `Lib\Yaml` {
		t.Errorf("once the class is gone the alias stands: %q", got)
	}
	if !idx.IsSubtypeOf("Mine", `Lib\Yaml`) {
		t.Error("and Mine extends what it stands for")
	}
}

func TestAnAliasOfOneOfTwoKnownClassesStandsForNeither(t *testing.T) {
	idx := aliasIndex(yamlClass, `namespace Alt; class Yaml {}`,
		`if (PHP_VERSION_ID > 80000) { class_alias('Lib\Yaml', 'Compat'); } else { class_alias('Alt\Yaml', 'Compat'); }
class_alias('Compat', 'Older');
if ($c) { class_alias('Gone', 'Partly'); } else { class_alias('Lib\Yaml', 'Partly'); }`)
	for _, name := range []string{"Compat", "Older"} {
		if sym := idx.Lookup(name); sym != nil || !idx.IsClassAlias(name) {
			t.Errorf("which class %s is can't be told: got %+v", name, sym)
		}
	}
	if got := aliasedFQN(idx.Lookup("Partly")); got != `Lib\Yaml` {
		t.Errorf("only one of the classes exists here, got %q", got)
	}
	idx.RemoveFile("file:///b.php")
	if got := aliasedFQN(idx.Lookup("Older")); got != `Lib\Yaml` {
		t.Errorf("with one class left the alias is that one, got %q", got)
	}
}

func TestClassAliasesFollowEditsAndRemoval(t *testing.T) {
	idx := aliasIndex(yamlClass, yamlAlias+"\nclass_alias('Lib\\Yaml', 'Legacy');")
	before, generation := idx.FileSurface("file:///b.php"), idx.Generation()
	idx.IndexFile("file:///b.php", "<?php\nclass_alias('Lib\\Base', 'Legacy');")
	if got := idx.Lookup(`Core\Yaml`); got != nil || idx.IsClassAlias(`Core\Yaml`) {
		t.Errorf("the edit dropped the alias, got %+v", got)
	}
	if got := aliasedFQN(idx.Lookup("Legacy")); got != `Lib\Base` {
		t.Errorf("the edit gave the alias another class, got %q", got)
	}
	if idx.FileSurface("file:///b.php") == before || idx.Generation() == generation {
		t.Error("other files read the file's aliases, so its surface and the generation change")
	}
	if got := idx.ClassAliases(`Lib\Yaml`); len(got) != 0 {
		t.Errorf("no alias of Lib\\Yaml is left: %+v", got)
	}
	idx.IndexFile("file:///c.php", "<?php\nclass_alias('Lib\\Base', 'Legacy');")
	idx.RemoveFile("file:///b.php")
	if got := aliasedFQN(idx.Lookup("Legacy")); got != `Lib\Base` {
		t.Errorf("another file declares the alias too, got %q", got)
	}
	idx.RemoveFile("file:///c.php")
	if idx.IsClassAlias("Legacy") || len(idx.classAliases.byName)+len(idx.classAliases.byTarget)+len(idx.classAliases.byFile) != 0 {
		t.Error("nothing is kept once the files are gone")
	}
}

func TestClassAliasesListsTheNamesOfAClass(t *testing.T) {
	idx := aliasIndex(yamlClass, "class_alias('Lib\\Yaml', 'Old');\nclass_alias(Old::class, 'Older');\nclass_alias('Lib\\Yaml', 'Old');\nclass_alias('Lib\\Yaml', 'Lib\\Base');")
	at := func(line int) textpos.Range { return symRange(line, 17, 4) }
	want := []ClassAlias{
		{Name: "Old", Target: `Lib\Yaml`, URI: "file:///b.php", Range: at(1)},
		{Name: "Old", Target: `Lib\Yaml`, URI: "file:///b.php", Range: at(3)},
		{Name: "Older", Target: "Old", URI: "file:///b.php"},
	}
	for _, name := range []string{`Lib\Yaml`, "Older"} {
		if got := idx.ClassAliases(name); !slices.Equal(got, want) {
			t.Errorf("ClassAliases(%s):\n got %+v\nwant %+v", name, got, want)
		}
	}
}

func TestAProjectWithoutClassAliasesHasNone(t *testing.T) {
	idx := aliasIndex(yamlClass)
	if got := idx.ClassAliases(`Lib\Yaml`); got != nil || idx.IsClassAlias(`Lib\Yaml`) {
		t.Errorf("aliases = %+v", got)
	}
}

func TestAReturnTypeNarrowsToASubclassOfAnAlias(t *testing.T) {
	idx := aliasIndex(yamlClass, yamlAlias, `class Mine extends \Core\Yaml {}
class Repo { function find(): \Lib\Base {} function old(): \Core\Yaml {} }`)
	for _, method := range []string{"Repo::find", "Repo::old"} {
		idx.RefineMethodReturnType(method, "Mine")
		if got := idx.Lookup(method).ReturnType.Text(); got != "Mine" {
			t.Errorf("%s returns %s, want Mine", method, got)
		}
	}
}

func TestSearchFindsClassAliases(t *testing.T) {
	idx := aliasIndex(yamlClass, yamlAlias+"\nclass_alias('Lib\\Yaml', 'Yamlish');\nclass_alias('Gone', 'YamlOfNothing');\nclass_alias('Lib\\Yaml', 'Core\\Deep\\Yaml');\nclass_alias('Lib\\Yaml', 'Yamlish');")
	if got := sortedFQNsOf(idx.SearchByPrefix("yaml")); !slices.Equal(got, []string{`Core\Deep\Yaml`, `Core\Yaml`, `Lib\Yaml`, "Yamlish"}) {
		t.Errorf("SearchByPrefix = %v", got)
	}
	syms, segments := idx.SearchByFQNPrefix(`core\`)
	if got := sortedFQNsOf(syms); !slices.Equal(got, []string{`Core\Yaml`}) || !slices.Equal(segments, []string{"Deep"}) {
		t.Errorf("SearchByFQNPrefix = %v, %v", got, segments)
	}
	if syms[0].Name != "Yaml" || syms[0].Kind != KindClass || syms[0].URI != "file:///a.php" {
		t.Errorf("the alias is offered under its own name, as the class: %+v", syms[0])
	}
}

func TestRenamingToAnAliasIsTaken(t *testing.T) {
	idx := aliasIndex(yamlClass, `class_alias('Lib\Yaml', 'Lib\Old'); class_alias('Gone', 'Lib\Lost');`)
	base := idx.Lookup(`Lib\Base`)
	for _, name := range []string{"Old", "old", "Lost"} {
		if idx.NameTaken(base, name) == nil {
			t.Errorf("Lib\\%s is an alias's name", name)
		}
	}
	if taken := idx.NameTaken(base, "Fresh"); taken != nil {
		t.Errorf("Lib\\Fresh is free: %+v", taken)
	}
}

func TestVendorClassAliasesSurviveTheCache(t *testing.T) {
	const uri = "file:///vendor/yaml.php"
	source := "<?php\n" + yamlClass + `class_alias(Yaml::class, 'Old'); class_alias('Lib\Yaml', 'Older');`
	p := NewIndex().PrepareFile(uri, source, SourceVendor)
	data, ok := EncodePrepared(p)
	if !ok {
		t.Fatal("not encoded")
	}
	decoded, err := DecodePrepared(uri, data)
	if err != nil {
		t.Fatal(err)
	}
	for name, prepared := range map[string]*PreparedFile{"parsed": p, "decoded": decoded} {
		idx := NewIndex()
		idx.CommitFile(prepared)
		if got := aliasedFQN(idx.Lookup("Older")); got != `Lib\Yaml` {
			t.Errorf("%s: Lookup(Older) = %q", name, got)
		}
		if aliases := idx.ClassAliases("Old"); len(aliases) != 2 || aliases[0].URI != uri {
			t.Errorf("%s: aliases = %+v", name, aliases)
		}
	}
}

type fileLoader map[string]string

func (l fileLoader) Load(fqn string) (LoadedClass, bool) {
	source, ok := l[fqn]
	return LoadedClass{URI: "file:///" + fqn + ".php", Source: source}, ok
}

func (fileLoader) Loaded(LoadedClass) {}

func TestLoadingAnAliasLoadsItsClass(t *testing.T) {
	idx := NewIndex()
	idx.SetClassLoader(fileLoader{
		`Core\Yaml`: "<?php\nclass_alias('Lib\\Yaml', 'Core\\Yaml');",
		`Lib\Yaml`:  "<?php\nnamespace Lib; class Yaml extends \\Older {}",
		"Older":     "<?php\nclass_alias('Root', 'Older');",
		"Root":      "<?php\nclass Root { function top() {} }",
		"Loop":      "<?php\nclass_alias('Loop', 'Loop');",
	})
	if got := aliasedFQN(idx.Lookup(`Core\Yaml`)); got != `Lib\Yaml` {
		t.Errorf("Lookup before the project is indexed = %q", got)
	}
	if got := sortedFQNsOf(idx.GetClassMembers(`Core\Yaml`)); !slices.Equal(got, []string{"Root::top"}) {
		t.Errorf("members = %v", got)
	}
	if idx.Lookup("Loop") != nil {
		t.Error("an alias of itself is no class")
	}
}

func TestTypeAliasesThroughAClassAlias(t *testing.T) {
	idx := aliasIndex("/** @phpstan-type Row array<string> */\nclass Table {}", `class_alias('Table', 'OldTable');`)
	if alias, ok := idx.LookupTypeAlias("OldTable", "Row"); !ok || alias.Type.Text() != "array<string>" {
		t.Errorf("LookupTypeAlias = %+v, %v", alias, ok)
	}
	if got := idx.TraitsOf("OldTable"); len(got) != 0 {
		t.Errorf("TraitsOf = %v", got)
	}
}

// BenchmarkLookupMissWithClassAliases is a miss in an index with aliases, as
// each unqualified name costs in a namespaced file.
func BenchmarkLookupMissWithClassAliases(b *testing.B) {
	idx := aliasIndex(yamlClass, yamlAlias)
	b.ReportAllocs()
	for b.Loop() {
		idx.Lookup(`App\Models\Missing`)
	}
}
