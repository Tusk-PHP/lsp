package symbols

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

const (
	contestedReal = "file:///app/web/core/node/src/Access.php"
	contestedStub = "file:///app/web/contrib/trash/tests/phpstan/Access.php"
	contestedSrc  = "<?php\nnamespace Drupal\\node;\ninterface Checks {}\ntrait Says { function t() {} }\nclass Base { function inherited() {} }\nclass Access extends Base implements Checks { use Says; public $real; function needsRebuild(): bool {} function shared(): int {} }\n"
	contestedFake = "<?php\nnamespace Drupal\\node;\nclass StubBase { function stubInherited() {} }\nclass Access extends StubBase { public $fake; function shared(): string {} function onlyStub() {} }\n"
)

func permutations(uris []string) [][]string {
	if len(uris) < 2 {
		return [][]string{uris}
	}
	var out [][]string
	for i := range uris {
		rest := slices.Delete(slices.Clone(uris), i, i+1)
		for _, p := range permutations(rest) {
			out = append(out, append([]string{uris[i]}, p...))
		}
	}
	return out
}

func wantClass(t *testing.T, idx *Index, fqn, uri string) {
	t.Helper()
	if sym := idx.Lookup(fqn); sym == nil || sym.URI != uri {
		t.Errorf("%s is %v, want the one in %s", fqn, sym, uri)
	}
}

func wantRealAccess(t *testing.T, idx *Index) {
	t.Helper()
	wantClass(t, idx, `Drupal\node\Access`, contestedReal)
	wantClass(t, idx, `Drupal\node\Access::shared`, contestedReal)
	for _, gone := range []string{`Drupal\node\Access::onlyStub`, `Drupal\node\Access::$fake`} {
		if sym := idx.Lookup(gone); sym != nil {
			t.Errorf("%s is the stub's, not the class's", gone)
		}
	}
	if len(idx.LookupByName("onlyStub")) != 0 {
		t.Error("the stub's method is found by name")
	}
	for _, name := range []string{"t", "needsRebuild", "inherited", "real"} {
		if len(idx.ClassMembersNamed(`Drupal\node\Access`, name)) != 1 {
			t.Errorf("Access has no member %s", name)
		}
	}
	if len(idx.ClassMembersNamed(`Drupal\node\Access`, "stubInherited")) != 0 {
		t.Error("the class inherits from the stub's parent")
	}
	if got := idx.DirectSubtypes(`Drupal\node\StubBase`); len(got) != 0 {
		t.Errorf("the stub's parent has subtypes %v", got)
	}
	if got := idx.DirectSubtypes(`Drupal\node\Base`); !slices.Equal(got, []string{`Drupal\node\Access`}) {
		t.Errorf("the class's parent has subtypes %v", got)
	}
}

func TestAStubLosesToTheClassWhateverTheOrder(t *testing.T) {
	src := map[string]string{contestedReal: contestedSrc, contestedStub: contestedFake}
	for _, order := range permutations([]string{contestedReal, contestedStub}) {
		idx := NewIndex()
		for _, uri := range order {
			idx.IndexFile(uri, src[uri])
		}
		wantRealAccess(t, idx)

		idx.IndexFile(contestedStub, contestedFake+"// edited\n")
		wantRealAccess(t, idx)
		idx.IndexFile(contestedReal, contestedSrc+"// edited\n")
		wantRealAccess(t, idx)

		idx.RemoveFile(contestedReal)
		wantClass(t, idx, `Drupal\node\Access`, contestedStub)
		wantClass(t, idx, `Drupal\node\Access::onlyStub`, contestedStub)
		if idx.Lookup(`Drupal\node\Access::needsRebuild`) != nil || len(idx.LookupByName("needsRebuild")) != 0 {
			t.Error("a deleted file's method is still there")
		}
		if len(idx.ClassMembersNamed(`Drupal\node\Access`, "stubInherited")) != 1 {
			t.Error("the stub doesn't inherit from its parent")
		}
		idx.IndexFile(contestedReal, contestedSrc)
		wantRealAccess(t, idx)
		idx.RemoveFile(contestedStub)
		wantRealAccess(t, idx)
	}
}

func TestTheAutoloadedDeclarationWinsWhateverTheOrder(t *testing.T) {
	const (
		loaded = "file:///app/tests/Support/Models/User.php"
		copied = "file:///app/src/legacy/User.php"
		vendor = "file:///app/vendor/acme/users/User.php"
	)
	paths := ClassPaths{Root: "/app", PSR4: map[string][]string{
		`App`:                {"/app/lib"},
		`App\Support\Models`: {"/app/tests/Support/Models"},
	}, Dirs: []string{"/app/vendor/acme/users"}}
	src := "<?php\nnamespace App\\Support\\Models;\nclass User {}\n"
	for _, order := range permutations([]string{loaded, copied, vendor}) {
		for _, late := range []bool{false, true} {
			idx := NewIndex()
			if !late {
				idx.SetClassPaths(paths)
			}
			for _, uri := range order {
				idx.IndexFile(uri, src)
			}
			if late {
				idx.SetClassPaths(paths)
			}
			wantClass(t, idx, `App\Support\Models\User`, loaded)
			idx.RemoveFile(loaded)
			wantClass(t, idx, `App\Support\Models\User`, vendor)
			idx.RemoveFile(vendor)
			wantClass(t, idx, `App\Support\Models\User`, copied)
		}
	}
}

func TestTheFirstDirectoryOfANamespaceWins(t *testing.T) {
	idx := NewIndex()
	idx.SetClassPaths(ClassPaths{Root: "/app", PSR4: map[string][]string{"App": {"/app/a", "/app/z"}}, Dirs: []string{"/app/fallback"}, Files: []string{"/app/x/mapped.php"}})
	for _, uri := range []string{"file:///app/a/User.php", "file:///app/z/User.php"} {
		idx.IndexFile(uri, "<?php namespace App; class User {}")
	}
	wantClass(t, idx, `App\User`, "file:///app/a/User.php")
	for _, uri := range []string{"file:///app/fallback/Post.php", "file:///app/zz/Post.php"} {
		idx.IndexFile(uri, "<?php class Post {}")
	}
	wantClass(t, idx, "Post", "file:///app/fallback/Post.php")
	for _, uri := range []string{"file:///app/x/mapped.php", "file:///app/zz/Mapped.php"} {
		idx.IndexFile(uri, "<?php class Mapped {}")
	}
	wantClass(t, idx, "Mapped", "file:///app/x/mapped.php")
}

func TestAnAutoloaderChangeChoosesAgain(t *testing.T) {
	idx := NewIndex()
	for _, dir := range []string{"a", "b"} {
		idx.IndexFile("file:///app/"+dir+"/User.php", "<?php namespace App; class User { function "+dir+"() {} }")
	}
	for _, dir := range []string{"a", "b", "a"} {
		idx.SetClassPaths(ClassPaths{Root: "/app", PSR4: map[string][]string{"App": {"/app/" + dir}}})
		wantClass(t, idx, `App\User`, "file:///app/"+dir+"/User.php")
		wantClass(t, idx, `App\User::`+dir, "file:///app/"+dir+"/User.php")
		if len(idx.LookupByName("a"))+len(idx.LookupByName("b")) != 1 {
			t.Error("the other declaration's method is found by name")
		}
	}
}

func TestTestFolders(t *testing.T) {
	idx := NewIndex()
	idx.SetClassPaths(ClassPaths{Root: "/home/tests/app"})
	for path, want := range map[string]bool{
		"/home/tests/app/src/A.php":                         false,
		"/home/tests/app/src/tests.php":                     false,
		"/home/tests/app/src/Latest/A.php":                  false,
		"/home/tests/app/Tests/A.php":                       true,
		"/home/tests/app/src/Test/Unit/A.php":               true,
		"/home/tests/app/stubs/A.php":                       true,
		"/home/tests/app/src/__fixtures__/A.php":            true,
		"/home/tests/app/vendor/php-stubs/wordpress/wp.php": true,
		"/home/other/fixture/A.php":                         true,
		"/home/tests/application/A.php":                     true,
		"/home/other/A.php":                                 false,
	} {
		if got := idx.paths.inTestFolder(path); got != want {
			t.Errorf("inTestFolder(%s) = %v", path, got)
		}
	}
}

func TestAnIDEHelpersDeclarationLosesToTheClass(t *testing.T) {
	const model, helper = "file:///app/Models/User.php", "file:///app/_ide_helper_models.php"
	idx := NewIndex()
	idx.IndexIDEHelperFile(helper, "<?php\n/** @property int $id */\nclass User {}\n")
	wantClass(t, idx, "User", helper)
	idx.IndexFile(model, "<?php class User { function posts() {} }")
	wantClass(t, idx, "User", model)
	if idx.Rivals("User") != nil {
		t.Error("the helper's class is a rival of the one it describes")
	}
}

func TestAProjectUnderATestFolderAndAClassOnlyTestsDeclare(t *testing.T) {
	idx := NewIndex()
	idx.SetClassPaths(ClassPaths{Root: "/app"})
	idx.IndexFile("file:///app/tests/Helper.php", "<?php class Helper { function help() {} }")
	wantClass(t, idx, "Helper::help", "file:///app/tests/Helper.php")
	for _, order := range permutations([]string{"file:///app/stubs/a/Own.php", "file:///app/stubs/b/Own.php"}) {
		idx := NewIndex()
		for _, uri := range order {
			idx.IndexFile(uri, "<?php class Own {}")
		}
		wantClass(t, idx, "Own", "file:///app/stubs/b/Own.php")
		if len(idx.Rivals("Own")) != 1 {
			t.Error("nothing tells the two apart, so they are rivals")
		}
	}
}

func TestRivalsAreTheDeclarationsNothingTellsApart(t *testing.T) {
	idx := NewIndex()
	for _, uri := range []string{"file:///app/a/User.php", "file:///app/b/User.php", "file:///app/tests/User.php"} {
		idx.IndexFile(uri, "<?php class User {}")
	}
	if got := idx.Rivals("User"); len(got) != 1 || got[0].URI != "file:///app/a/User.php" {
		t.Errorf("rivals are %v", got)
	}
	if idx.Rivals("Nobody") != nil {
		t.Error("an unknown class has rivals")
	}
	idx.SetClassPaths(ClassPaths{Dirs: []string{"/app/b"}})
	if got := idx.Rivals("User"); got != nil {
		t.Errorf("Composer loads the one in b, yet it has rivals %v", got)
	}
}

func TestABuiltinIsNoRivalOfTheClassDeclaredOverIt(t *testing.T) {
	idx := NewIndex()
	idx.RegisterBuiltins()
	idx.IndexFile("file:///app/stubs/Countable.php", "<?php interface Countable { function mine(); }")
	wantClass(t, idx, "Countable", "file:///app/stubs/Countable.php")
	if got := idx.Rivals("Countable"); got != nil {
		t.Errorf("rivals are %v", got)
	}
	idx.RemoveFile("file:///app/stubs/Countable.php")
	if sym := idx.Lookup("Countable::count"); sym == nil || sym.Source != SourceBuiltin {
		t.Errorf("Countable::count is %v, want the builtin back", sym)
	}
}

func TestFunctionsAndClassesOfOneNameAreBothFound(t *testing.T) {
	const class, function = "file:///app/a.php", "file:///app/b.php"
	src := map[string]string{class: "<?php class thing extends Base {}", function: "<?php function thing() {}"}
	for _, order := range permutations([]string{class, function}) {
		idx := NewIndex()
		for _, uri := range order {
			idx.IndexFile(uri, src[uri])
		}
		if sym := idx.LookupFold("THING", (*Symbol).IsClassLike); sym == nil || sym.URI != class {
			t.Errorf("the class is %v", sym)
		}
		if sym := idx.LookupFold("thing", func(s *Symbol) bool { return s.Kind == KindFunction }); sym == nil || sym.URI != function {
			t.Errorf("the function is %v", sym)
		}
		if len(idx.Subclasses("Base")) != 1 {
			t.Error("the class lost its parent to the function")
		}
		if idx.Rivals("thing") != nil {
			t.Error("a function is no rival of a class")
		}
	}
}

func TestMembersOtherFilesAddFollowTheChosenClass(t *testing.T) {
	const helper = "file:///app/_ide_helper_models.php"
	member := func(idx *Index) *Symbol {
		if named := idx.ClassMembersNamed(`Drupal\node\Access`, "column"); len(named) > 0 {
			return named[0]
		}
		return nil
	}
	idx := NewIndex()
	idx.IndexFile(contestedStub, contestedFake)
	idx.IndexIDEHelperFile(helper, "<?php\nnamespace Drupal\\node;\n/** @property int $column\n * @property int $real */\nclass Access {}\n")
	if member(idx) == nil {
		t.Fatal("the helper's property isn't on the class")
	}
	idx.IndexFile(contestedReal, contestedSrc)
	if member(idx) == nil {
		t.Error("the helper's property stayed on the stub")
	}
	if got := idx.ClassMembersNamed(`Drupal\node\Access`, "real"); len(got) != 1 || got[0].IsVirtual() {
		t.Errorf("$real is %v, want the declared one alone", got)
	}
	idx.IndexFile(contestedReal, contestedSrc+"// edited\n")
	if len(idx.ClassMembersNamed(`Drupal\node\Access`, "column")) != 1 {
		t.Error("an edit lost or doubled the helper's property")
	}
	idx.RemoveFile(contestedReal)
	if member(idx) == nil {
		t.Error("the helper's property went away with the class it was on")
	}
	idx.RemoveFile(helper)
	if member(idx) != nil {
		t.Error("a removed helper's property is still there")
	}
}

func TestVirtualMembersGoToTheirFilesOwnDeclaration(t *testing.T) {
	idx := NewIndex()
	idx.IndexFile(contestedReal, contestedSrc)
	idx.IndexFile(contestedStub, contestedFake)
	virtual := func(name string) *Symbol {
		return &Symbol{Name: name, FQN: `Drupal\node\Access::` + name, Kind: KindProperty, URI: contestedStub, Flags: FlagVirtual}
	}
	for range 2 {
		idx.AddVirtualMembers(`Drupal\node\Access`, []*Symbol{virtual("$derived"), virtual("$fake"), {Name: "$column", FQN: `Drupal\node\Access::$column`, Kind: KindProperty, Flags: FlagVirtual}})
	}
	if len(idx.ClassMembersNamed(`Drupal\node\Access`, "derived")) != 0 {
		t.Error("the stub's derived property is on the class")
	}
	if len(idx.ClassMembersNamed(`Drupal\node\Access`, "column")) != 1 {
		t.Error("a member no declaration's file gives isn't on the class")
	}
	own := idx.In(contestedStub)
	if len(own.ClassMembersNamed(`Drupal\node\Access`, "derived")) != 1 || len(own.ClassMembersNamed(`Drupal\node\Access`, "fake")) != 1 {
		t.Error("the stub has its derived property once, and no copy of the one it declares")
	}
}

func TestAnAliasStillLosesToAContestedClass(t *testing.T) {
	idx := NewIndex()
	idx.IndexFile("file:///app/alias.php", "<?php class Real { function r() {} } class_alias('Real', 'Drupal\\node\\Access');")
	idx.IndexFile(contestedStub, contestedFake)
	wantClass(t, idx, `Drupal\node\Access`, contestedStub)
	idx.IndexFile(contestedReal, contestedSrc)
	wantClass(t, idx, `Drupal\node\Access`, contestedReal)
	idx.RemoveFile(contestedReal)
	idx.RemoveFile(contestedStub)
	wantClass(t, idx, `Drupal\node\Access`, "file:///app/alias.php")
}

func TestAFilesOwnDeclarationInItsView(t *testing.T) {
	idx := NewIndex()
	if (*Index)(nil).In(contestedStub) != nil {
		t.Error("no index has no view")
	}
	idx.IndexFile(contestedReal, contestedSrc)
	idx.IndexFile(contestedStub, contestedFake)
	idx.IndexFile("file:///app/other.php", "<?php class Other {}")
	if idx.In(contestedReal) != idx || idx.In("file:///app/other.php") != idx || idx.File() != "" {
		t.Error("a file whose declarations were chosen needs no view")
	}
	const access = `Drupal\node\Access`
	own := idx.In(contestedStub)
	if own.File() != contestedStub {
		t.Errorf("the view is of %q", own.File())
	}
	wantClass(t, own, access, contestedStub)
	wantClass(t, own, access+"::shared", contestedStub)
	wantClass(t, own, access+"::onlyStub", contestedStub)
	if own.Lookup(access+"::needsRebuild") != nil {
		t.Error("the stub has the class's method")
	}
	if sym := own.LookupFold(`drupal\NODE\access`, nil); sym == nil || sym.URI != contestedStub {
		t.Errorf("found %v without its case", sym)
	}
	for name, want := range map[string]int{"stubInherited": 1, "shared": 1, "t": 0, "needsRebuild": 0} {
		if got := len(own.ClassMembersNamed(access, name)); got != want {
			t.Errorf("the stub has %d members %s, want %d", got, name, want)
		}
	}
	if got := own.GetInheritanceChain(access); !slices.Equal(got, []string{`Drupal\node\StubBase`}) {
		t.Errorf("the stub extends %v", got)
	}
	if own.IsSubtypeOf(access, `Drupal\node\Checks`) || !own.IsSubtypeOf(access, `Drupal\node\StubBase`) {
		t.Error("the stub has the class's supertypes")
	}
	if len(own.TraitsOf(access)) != 0 || len(own.GetImplementedInterfaces(access)) != 0 {
		t.Error("the stub uses and implements what the class does")
	}
	if sym := own.LookupOwnMember(access, "onlyStub"); sym == nil || sym.URI != contestedStub {
		t.Errorf("its own method is %v", sym)
	}
	if defs := own.Definitions(access); len(defs) != 2 || defs[0].URI != contestedStub {
		t.Errorf("definitions are %v, want the file's own first", defs)
	}
	if own.Rivals(access) != nil {
		t.Error("the file's own declaration has rivals")
	}
	wantRealAccess(t, idx)
}

func TestTheLastOfOneFilesDeclarationsWins(t *testing.T) {
	idx := NewIndex()
	idx.IndexFile("file:///app/a.php", "<?php if ($x) { class Twice { function first() {} } } else { class Twice { function second() {} } }")
	if idx.Lookup("Twice::second") == nil || idx.Lookup("Twice::first") != nil {
		t.Error("the class is not the file's last declaration of it")
	}
	idx.RemoveFile("file:///app/a.php")
	if idx.Lookup("Twice") != nil || idx.Lookup("Twice::second") != nil || len(idx.shadowed) != 0 {
		t.Error("a deleted file's classes are still there")
	}
}

func TestTheChoiceIsThatOfAFreshIndexAfterAnyEdits(t *testing.T) {
	rng := rand.New(rand.NewPCG(8, 72))
	uris := []string{
		"file:///app/lib/A.php", "file:///app/src/one.php", "file:///app/src/two.php",
		"file:///app/tests/A.php", "file:///app/vendor/x/stubs/A.php", "file:///app/vendor/x/A.php",
	}
	source := func(uri string) SymbolSource {
		if strings.Contains(uri, "/vendor/") {
			return SourceVendor
		}
		return SourceProject
	}
	file := func() string {
		var b strings.Builder
		b.WriteString("<?php\nnamespace N;\n")
		for _, name := range []string{"A", "B", "Up"} {
			switch rng.IntN(5) {
			case 0:
			case 1:
				fmt.Fprintf(&b, "function %s() {}\n", name)
			case 2:
				fmt.Fprintf(&b, "/** @property int $m%d\n * @method int m%d() */\ninterface %s { function m%d(); }\n", rng.IntN(3), rng.IntN(3), name, rng.IntN(3))
			default:
				fmt.Fprintf(&b, "/** @property int $m%d */\nclass %s extends P%d { public $m%d; function m%d() {} }\n", rng.IntN(3), name, rng.IntN(2), rng.IntN(3), rng.IntN(3))
			}
		}
		return b.String()
	}
	state := func(idx *Index) string {
		var lines []string
		for fqn, sym := range idx.symbols {
			lines = append(lines, fmt.Sprint(fqn, " ", sym.Kind, sym.URI, sym.Range, idx.inheritanceMap[fqn], len(idx.ClassMembersNamed(fqn, "m1"))))
		}
		for name, fqns := range idx.nameIndex {
			lines = append(lines, fmt.Sprint(name, slices.Sorted(slices.Values(fqns))))
		}
		for fqn, defs := range idx.shadowed {
			for _, def := range defs {
				lines = append(lines, fmt.Sprint("shadowed ", fqn, def.URI, def.Range))
			}
		}
		for parent, children := range idx.childrenMap {
			lines = append(lines, fmt.Sprint(parent, slices.Sorted(slices.Values(children))))
		}
		slices.Sort(lines)
		return strings.Join(lines, "\n")
	}
	paths := []ClassPaths{{Root: "/app"}, {Root: "/app", PSR4: map[string][]string{"N": {"/app/lib"}}}, {Root: "/app", Dirs: []string{"/app/vendor/x"}}}
	idx, now, files := NewIndex(), 0, map[string]string{}
	for step := range 1500 {
		uri := uris[rng.IntN(len(uris))]
		switch rng.IntN(8) {
		case 0:
			idx.RemoveFile(uri)
			delete(files, uri)
		case 1:
			now = rng.IntN(len(paths))
			idx.SetClassPaths(paths[now])
		default:
			files[uri] = file()
			idx.IndexFileWithSource(uri, files[uri], source(uri))
		}
		fresh := NewIndex()
		fresh.SetClassPaths(paths[now])
		for _, i := range rng.Perm(len(uris)) {
			if src, ok := files[uris[i]]; ok {
				fresh.IndexFileWithSource(uris[i], src, source(uris[i]))
			}
		}
		if got, want := state(idx), state(fresh); got != want {
			t.Fatalf("step %d: the edited index has\n%s\n\na fresh one\n%s", step, got, want)
		}
	}
}

func TestTraitMembersOfOneDeclaration(t *testing.T) {
	idx := NewIndex()
	if idx.In(contestedReal) != idx {
		t.Error("an index with no contested name needs no view")
	}
	idx.IndexFile("file:///traits.php", "<?php trait T { function t() {} } trait U { function u() {} }")
	idx.IndexFile("file:///a.php", "<?php class A { use T; }")
	idx.IndexFile("file:///b.php", "<?php class A { use U; }")
	for _, def := range idx.Definitions("A") {
		want := map[string]string{"file:///a.php": "t", "file:///b.php": "u"}[def.URI]
		if got := idx.DeclaredTraitMembers(def); len(got) != 1 || got[0].Name != want {
			t.Errorf("in %s the traits give %v, want %s()", def.URI, got, want)
		}
	}
}

func BenchmarkIndexContestedClass(b *testing.B) {
	const declarations = 200
	uris, texts := make([]string, declarations), [2][]string{}
	for i := range uris {
		uris[i] = fmt.Sprintf("file:///app/src/m%d/tests/fixtures/Foo.php", i)
		for v := range texts {
			texts[v] = append(texts[v], fmt.Sprintf("<?php\nclass Foo { function a%d() {} function b() {} } // %d\n", i, v))
		}
	}
	idx := NewIndex()
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		idx.IndexFile(uris[i%declarations], texts[i/declarations%2][i%declarations])
	}
}
