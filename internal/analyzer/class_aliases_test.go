package analyzer

import (
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
)

// aliasedSources has a class, lib/Yaml.php, with an alias of the same short
// name and one of another, as Drupal's Yaml has, and an alias of an alias.
func aliasedSources() map[string]string {
	return map[string]string{
		"file:///lib/Yaml.php": "<?php\nnamespace Lib;\nclass Yaml { public function dump(): void {} public function __construct() {} }\n",
		"file:///aliases.php": `<?php
class_alias('\Lib\Yaml', '\Core\Yaml');
class_alias(\Lib\Yaml::class, 'Legacy');
class_alias('Legacy', 'Ancient');
`,
		"file:///own.php":    "<?php\nnamespace App;\nuse Lib\\Yaml;\nfunction own(Yaml $y) { return new Yaml(); }\n",
		"file:///core.php":   "<?php\nnamespace App;\nuse Core\\Yaml;\n/** @var Yaml $y */\n$y = new Yaml();\n$y->dump();\n",
		"file:///legacy.php": "<?php\n$y = new Legacy();\n/** @var \\Lib\\Yaml|Legacy $z */\n$z = new \\Core\\Yaml(); new Ancient();\n",
		"file:///group.php":  "<?php\nnamespace App;\nuse Core\\{Yaml};\nnew Yaml();\n",
	}
}

var (
	ownYaml = []string{
		"aliases.php:1:18", "aliases.php:2:17", "lib/Yaml.php:2:6",
		"legacy.php:2:14", "own.php:2:8", "own.php:3:13", "own.php:3:35",
	}
	aliasedYaml = []string{
		"aliases.php:3:13", "core.php:2:9", "core.php:3:9", "core.php:4:9", "group.php:2:10", "group.php:3:4",
		"legacy.php:1:9", "legacy.php:2:19", "legacy.php:3:15", "legacy.php:3:27",
	}
)

func TestReferencesOfAClassIncludeItsAliases(t *testing.T) {
	sources := aliasedSources()
	want := slices.Sorted(slices.Values(slices.Concat(ownYaml, aliasedYaml)))
	for _, at := range []struct{ uri, needle string }{
		{"file:///lib/Yaml.php", "Yaml {"}, {"file:///core.php", "Yaml();"}, {"file:///legacy.php", "Legacy()"}, {"file:///legacy.php", "Ancient()"},
	} {
		var got []string
		for _, loc := range referencesIn(t, sources, at.uri, at.needle) {
			got = append(got, loc[:strings.LastIndexByte(loc, '-')])
		}
		if slices.Sort(got); !slices.Equal(got, want) {
			t.Errorf("references at %s in %s:\n got %v\nwant %v", at.needle, at.uri, got, want)
		}
	}
}

func TestRenamingAClassLeavesItsAliases(t *testing.T) {
	want := slices.Sorted(slices.Values(ownYaml))
	if got := renamedAt(t, aliasedSources(), "file:///own.php", "Yaml()", "Neon"); !slices.Equal(got, want) {
		t.Errorf("the uses written with an alias keep it, and the call that declares the alias names the class anew:\n got %v\nwant %v", got, want)
	}
}

func TestAnAliasCantBeRenamedFromAUse(t *testing.T) {
	sources := aliasedSources()
	a, read := setupRenameAnalyzer(sources)
	for _, at := range []struct {
		uri, needle string
		renamable   bool
	}{
		{"file:///core.php", "Yaml;", false},
		{"file:///core.php", "Yaml();", false},
		{"file:///group.php", "Yaml}", false},
		{"file:///legacy.php", "Legacy()", false},
		{"file:///legacy.php", `Yaml();`, false},
		{"file:///legacy.php", "Ancient()", false},
		{"file:///aliases.php", `Core\Yaml`, false},
		{"file:///aliases.php", `Ancient'`, false},
		{"file:///own.php", "Yaml;", true},
		{"file:///own.php", "Yaml()", true},
		{"file:///aliases.php", "Yaml::class", true},
		{"file:///core.php", "dump", true},
	} {
		pos := positionOf(t, sources[at.uri], at.needle)
		if got := a.PrepareRename(at.uri, sources[at.uri], pos) != nil; got != at.renamable {
			t.Errorf("PrepareRename at %s in %s: %v, want %v", at.needle, at.uri, got, at.renamable)
		}
		edit, _ := a.Rename(t.Context(), at.uri, sources[at.uri], pos, "neon", read)
		if got := edit != nil; got != at.renamable {
			t.Errorf("Rename at %s in %s: %v, want %v", at.needle, at.uri, got, at.renamable)
		}
	}
}

func TestDefinitionOfAnAliasIsItsClass(t *testing.T) {
	sources := aliasedSources()
	a, _ := setupRenameAnalyzer(sources)
	for _, at := range []struct {
		uri, needle string
		line, col   int
	}{
		{"file:///core.php", "Yaml;", 2, 6},
		{"file:///core.php", "Yaml();", 2, 6},
		{"file:///core.php", "dump", 2, 29},
		{"file:///legacy.php", "Ancient()", 2, 6},
	} {
		loc := a.FindDefinition(at.uri, sources[at.uri], positionOf(t, sources[at.uri], at.needle))
		if loc == nil || loc.URI != "file:///lib/Yaml.php" || loc.Range.Start != (protocol.Position{Line: at.line, Character: at.col}) {
			t.Errorf("definition at %s in %s = %+v", at.needle, at.uri, loc)
		}
	}
}

func TestHighlightsOfAClassIncludeItsAliases(t *testing.T) {
	sources := aliasedSources()
	a, _ := setupRenameAnalyzer(sources)
	source := sources["file:///legacy.php"]
	if got := highlightLines(a, "file:///legacy.php", source, positionOf(t, source, "Legacy()")); !slices.Equal(got, []int{1, 2, 2, 3, 3}) {
		t.Errorf("highlighted lines: %v", got)
	}
}

func TestIncomingCallsOfAConstructorIncludeItsAliases(t *testing.T) {
	sources := aliasedSources()
	a, read := setupRenameAnalyzer(sources)
	items := a.PrepareCallHierarchy("file:///lib/Yaml.php", sources["file:///lib/Yaml.php"], positionOf(t, sources["file:///lib/Yaml.php"], "__construct"))
	if len(items) != 1 {
		t.Fatalf("items = %+v", items)
	}
	calls, _ := a.IncomingCalls(t.Context(), items[0], read)
	var from []string
	for _, call := range calls {
		from = append(from, call.From.Name)
	}
	slices.Sort(from)
	if want := []string{"core.php", "group.php", "legacy.php", "own"}; !slices.Equal(from, want) {
		t.Errorf("incoming calls from %v, want %v", from, want)
	}
}

func TestReferencesInVendorAliasCalls(t *testing.T) {
	sources := map[string]string{"file:///Yaml.php": "<?php\nclass Yaml {}\n"}
	a, read := setupRenameAnalyzer(sources)
	a.index.IndexFileWithSource("file:///vendor/a.php", "<?php\nclass_alias('Yaml', 'Old');\n", 2)
	pos := positionOf(t, sources["file:///Yaml.php"], "Yaml {")
	if refs := a.FindAllReferences("file:///Yaml.php", sources["file:///Yaml.php"], pos, read); len(refs) != 2 {
		t.Errorf("references = %+v", refs)
	}
	edit, err := a.Rename(t.Context(), "file:///Yaml.php", sources["file:///Yaml.php"], pos, "Neon", read)
	if err != nil || len(edit.Changes) != 1 || len(edit.Changes["file:///Yaml.php"]) != 1 {
		t.Errorf("a dependency's file isn't edited: %+v, %v", edit, err)
	}
}

func TestRenameFilesKeepsAliasesOfTheMovedClass(t *testing.T) {
	got := renameFiles(t, map[string]string{
		"/p/app/Models/Post.php": "<?php\nnamespace App\\Models;\nclass Post { function author(): Writer {} }\n",
		"/p/app/Models/User.php": "<?php\nnamespace App\\Models;\nclass User {}\nclass_alias(User::class, 'App\\Models\\Writer');\n",
		"/p/app/aliases.php":     "<?php\nclass_alias('App\\Models\\Post', 'Post');\nclass_alias('\\\\App\\\\Models\\\\Post', 'OldPost');\nclass_alias(\\App\\Models\\Post::class, 'OlderPost');\nclass_alias('App\\Models\\User', 'User');\nnew Post();\n",
	}, "/p/app/Models/Post.php", "/p/app/Blog/Article.php")
	wantFiles(t, got, map[string]string{
		"/p/app/Models/Post.php": "<?php\nnamespace App\\Blog;\nuse App\\Models\\Writer;\n\nclass Article { function author(): Writer {} }\n",
		"/p/app/aliases.php":     "<?php\nclass_alias('App\\Blog\\Article', 'Post');\nclass_alias('\\\\App\\\\Blog\\\\Article', 'OldPost');\nclass_alias(\\App\\Blog\\Article::class, 'OlderPost');\nclass_alias('App\\Models\\User', 'User');\nnew Post();\n",
	})
}
