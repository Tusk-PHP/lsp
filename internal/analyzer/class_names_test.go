package analyzer

import (
	"context"
	"slices"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/framework/laravel"
	"github.com/Tusk-PHP/lsp/internal/framework/magento"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const (
	classOtherURI = "file:///other.php"
	classUseURI   = "file:///use.php"
	classOther    = "<?php\nnamespace Other;\nclass Box { static function make() {} }\nfunction go() {}\nnew Box();\n"
	classUse      = `<?php
namespace App;
new Box();
Box::make();
function f(Box $b): ?Box {}
class Kid extends Box {}
/** @param Box $b see Box */
function g($b) {}
new \Other\Box();
\Other\Box::make();
use function Nope\go;
use Nope\Box as Nope;
namespace Third;
use Other\Box;
use function Other\go;
new Box();
Box::make();
/** @return Box */
function h() { go(); }
`
)

var otherBox = []string{"other.php:2:6", "other.php:4:4", "use.php:13:10", "use.php:15:4", "use.php:16:0", "use.php:17:12", "use.php:8:11", "use.php:9:7"}

func classAnalyzer() (*Analyzer, func(string) string) {
	sources := map[string]string{classOtherURI: classOther, classUseURI: classUse}
	idx := symbols.NewIndex()
	for uri, src := range sources {
		idx.IndexFile(uri, src)
	}
	return NewAnalyzer(idx, nil), func(uri string) string { return sources[uri] }
}

func editPlaces(edit *protocol.WorkspaceEdit) []string {
	var got []string
	if edit != nil {
		for uri, edits := range edit.Changes {
			for _, e := range edits {
				got = append(got, places(uri, e.Range)...)
			}
		}
	}
	slices.Sort(got)
	return got
}

func TestReferencesLeaveOutSameNamedClassesOfOtherNamespaces(t *testing.T) {
	a, read := classAnalyzer()
	for _, c := range []struct {
		name, uri string
		at        protocol.Position
		want      []string
	}{
		{"class", classOtherURI, protocol.Position{Line: 2, Character: 7}, otherBox},
		{"method", classOtherURI, protocol.Position{Line: 2, Character: 29}, []string{"other.php:2:28", "use.php:16:5", "use.php:9:12"}},
		{"function", classOtherURI, protocol.Position{Line: 3, Character: 10}, []string{"other.php:3:9", "use.php:14:19", "use.php:18:15"}},
		{"unknown class", classUseURI, protocol.Position{Line: 2, Character: 5}, nil},
		{"method of an unknown class", classUseURI, protocol.Position{Line: 3, Character: 6}, nil},
		{"unknown imported function", classUseURI, protocol.Position{Line: 10, Character: 19}, nil},
		{"unknown class in PHPDoc", classUseURI, protocol.Position{Line: 6, Character: 12}, nil},
		{"word in PHPDoc", classUseURI, protocol.Position{Line: 6, Character: 23}, nil},
	} {
		var got []string
		for _, loc := range a.FindAllReferences(c.uri, read(c.uri), c.at, read) {
			got = append(got, places(loc.URI, loc.Range)...)
		}
		slices.Sort(got)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: references = %v, want %v", c.name, got, c.want)
		}
		edit, err := a.Rename(context.Background(), c.uri, read(c.uri), c.at, "renamed", read)
		if err != nil {
			t.Errorf("%s: rename: %v", c.name, err)
		}
		if got := editPlaces(edit); !slices.Equal(got, c.want) {
			t.Errorf("%s: rename edits %v, want %v", c.name, got, c.want)
		}
	}
}

func TestReferencesInPHPDocGoByItsNamespaceBlock(t *testing.T) {
	src := "<?php\nnamespace A;\nclass Box {}\n/** @var Box $a */\nnamespace B;\n/** @var Box $b */\n/** @var \\A\\Box $c */\n$x = 1;\n"
	idx := symbols.NewIndex()
	idx.IndexFile("file:///blocks.php", src)
	a := NewAnalyzer(idx, nil)
	var got []string
	for _, loc := range a.FindReferences("file:///blocks.php", src, protocol.Position{Line: 2, Character: 7}) {
		got = append(got, places(loc.URI, loc.Range)...)
	}
	slices.Sort(got)
	if want := []string{"blocks.php:2:6", "blocks.php:3:9", "blocks.php:6:12"}; !slices.Equal(got, want) {
		t.Errorf("references = %v, want %v", got, want)
	}
}

func TestDefinitionOfAClassLooksWherePHPDoes(t *testing.T) {
	a, _ := classAnalyzer()
	for _, c := range []struct {
		at   protocol.Position
		want string
	}{
		{protocol.Position{Line: 2, Character: 5}, ""},
		{protocol.Position{Line: 3, Character: 1}, ""},
		{protocol.Position{Line: 3, Character: 6}, ""},
		{protocol.Position{Line: 6, Character: 12}, ""},
		{protocol.Position{Line: 6, Character: 23}, "other.php:2:6"},
		{protocol.Position{Line: 8, Character: 12}, "other.php:2:6"},
		{protocol.Position{Line: 10, Character: 19}, ""},
		{protocol.Position{Line: 14, Character: 20}, "other.php:3:9"},
		{protocol.Position{Line: 15, Character: 5}, "other.php:2:6"},
		{protocol.Position{Line: 16, Character: 6}, "other.php:2:28"},
	} {
		got := ""
		if loc := a.FindDefinition(classUseURI, classUse, c.at); loc != nil {
			got = places(loc.URI, loc.Range)[0]
		}
		if got != c.want {
			t.Errorf("%v: definition = %q, want %q", c.at, got, c.want)
		}
	}
}

func TestAClassNameIsNotAMemberOfTheClassAroundIt(t *testing.T) {
	sources := map[string]string{
		"file:///size.php": "<?php\nnamespace App;\nclass Size {}\n",
		"file:///plan.php": "<?php\nnamespace App;\nclass Plan { const Size = 1; function f(): Size { return new Size; } }\n",
	}
	for _, c := range []struct {
		uri, needle string
		want        []string
	}{
		{"file:///size.php", "Size {}", []string{"plan.php:2:43-47", "plan.php:2:61-65", "size.php:2:6-10"}},
		{"file:///plan.php", "Size = 1", []string{"plan.php:2:19-23"}},
	} {
		if got := referencesIn(t, sources, c.uri, c.needle); !slices.Equal(got, c.want) {
			t.Errorf("references of %q = %v, want %v", c.needle, got, c.want)
		}
	}
}

func TestDefinitionOfAClassAFrameworkMakes(t *testing.T) {
	aliased := symbols.NewIndex()
	aliased.IndexFile("file:///Route.php", "<?php\nnamespace Illuminate\\Support\\Facades;\nclass Route { static function get() {} }\n")
	aliases := laravel.NewAliases(t.TempDir(), aliased.GrammarOf)
	aliases.Load()
	aliased.SetClassGenerator(aliases)

	generated := symbols.NewIndex()
	generated.IndexFile("file:///Item.php", "<?php\nnamespace Shop;\nclass Item {}\n")
	generated.SetClassGenerator(magento.GeneratedClasses{})

	for _, c := range []struct {
		idx          *symbols.Index
		source, name string
		found        bool
	}{
		{aliased, "<?php\nRoute::get();\n", "Route", true},
		{aliased, "<?php\nRoute::get();\n", "get", true},
		{aliased, "<?php\nnamespace App;\nuse Route;\nRoute::get();\n", "Route::", true},
		{aliased, "<?php\nnamespace App;\nRoute::get();\n", "Route", false},
		{aliased, "<?php\nnamespace App;\nRoute::get();\n", "get", false},
		{generated, "<?php\nnamespace Shop;\nnew ItemFactory();\n", "ItemFactory", true},
		{generated, "<?php\nnew ItemFactory();\n", "ItemFactory", false},
	} {
		loc := NewAnalyzer(c.idx, nil).FindDefinition("file:///use.php", c.source, positionOf(t, c.source, c.name))
		if (loc != nil) != c.found {
			t.Errorf("%q: definition of %s = %+v, want one: %v", c.source, c.name, loc, c.found)
		}
	}
}

func TestAClassInAStringIsTheSameHoweverItsSeparatorsAreWritten(t *testing.T) {
	a, read := classAnalyzer()
	const uri = "file:///strings.php"
	for _, name := range []string{`'Other\Box'`, `'Other\\Box'`, `'\Other\Box'`, `'\\Other\\Box'`, `"Other\\Box"`} {
		src := "<?php\n$c = " + name + ";\n"
		at := protocol.Position{Line: 1, Character: 5 + len(name) - 3}
		var got []string
		for _, loc := range a.FindAllReferences(uri, src, at, read) {
			got = append(got, places(loc.URI, loc.Range)...)
		}
		slices.Sort(got)
		if !slices.Equal(got, otherBox) {
			t.Errorf("%s: references = %v, want %v", name, got, otherBox)
		}
		if a.PrepareRename(uri, src, at) == nil {
			t.Errorf("%s: rename is refused", name)
		}
		edit, err := a.Rename(context.Background(), uri, src, at, "Crate", read)
		if got := editPlaces(edit); err != nil || !slices.Equal(got, otherBox) {
			t.Errorf("%s: rename edits %v (%v), want %v", name, got, err, otherBox)
		}
	}
}

func TestAnAliasInAStringWithEscapedSeparatorsIsNotRenamed(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///box.php", "<?php\nnamespace Other;\nclass Box {}\nclass_alias(Box::class, 'Old\\Box');\n")
	a := NewAnalyzer(idx, nil)
	for _, name := range []string{`'Old\Box'`, `'Old\\Box'`} {
		src := "<?php\n$c = " + name + ";\n"
		at := protocol.Position{Line: 1, Character: 5 + len(name) - 3}
		if got := a.PrepareRename("file:///strings.php", src, at); got != nil {
			t.Errorf("%s: an alias can be renamed: %+v", name, got)
		}
		if a.FindReferences("file:///strings.php", src, at) == nil {
			t.Errorf("%s: the alias has no references", name)
		}
	}
}
