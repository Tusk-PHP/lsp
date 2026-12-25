package analyzer

import (
	"context"
	"maps"
	"slices"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/composer"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

var appAutoload = []composer.AutoloadEntry{{Namespace: "App", Path: "/p/app"}, {Namespace: "Tests", Path: "/p/tests"}}

// renameFiles applies the edits RenameFiles returns for the renames, given as
// old and new paths in turn, and returns the changed files by path.
func renameFiles(t *testing.T, sources map[string]string, renames ...string) map[string]string {
	t.Helper()
	byURI := make(map[string]string, len(sources))
	for path, src := range sources {
		byURI[symbols.PathToURI(path)] = src
	}
	a, _ := setupRenameAnalyzer(byURI)
	var files []protocol.FileRename
	for pair := range slices.Chunk(renames, 2) {
		files = append(files, protocol.FileRename{OldURI: symbols.PathToURI(pair[0]), NewURI: symbols.PathToURI(pair[1])})
	}
	edit := a.RenameFiles(context.Background(), files, appAutoload, nil)
	out := map[string]string{}
	if edit == nil {
		return out
	}
	for uri, edits := range edit.Changes {
		path, err := symbols.URIToPath(uri)
		if err != nil {
			t.Fatal(err)
		}
		out[path] = applyEdits(byURI[uri], edits)
	}
	return out
}

func wantFiles(t *testing.T, got, want map[string]string) {
	t.Helper()
	for path, src := range want {
		if got[path] != src {
			t.Errorf("%s =\n%s\nwant\n%s", path, got[path], src)
		}
	}
	for path := range maps.Keys(got) {
		if _, ok := want[path]; !ok {
			t.Errorf("%s changed:\n%s", path, got[path])
		}
	}
}

func TestRenameFilesRenamesTheClassAndItsReferences(t *testing.T) {
	got := renameFiles(t, map[string]string{
		"/p/app/Models/Post.php": `<?php

namespace App\Models;

class Post
{
    public static function make(): Post { return new Post(); }
}
`,
		"/p/app/Models/User.php": `<?php

namespace App\Models;

class User
{
    /** @var Post[] */
    public array $posts;
    public function latest(): ?Post {}
}
`,
		"/p/app/Http/Show.php": `<?php

namespace App\Http;

use App\Models\Post;

class Show
{
    /** @param Post|\App\Models\Post $post */
    public function run(Post $post) { return \App\Models\Post::class . 'Post' . PostX::class; }
}
`,
	}, "/p/app/Models/Post.php", "/p/app/Models/Article.php")
	wantFiles(t, got, map[string]string{
		"/p/app/Models/Post.php": `<?php

namespace App\Models;

class Article
{
    public static function make(): Article { return new Article(); }
}
`,
		"/p/app/Models/User.php": `<?php

namespace App\Models;

class User
{
    /** @var Article[] */
    public array $posts;
    public function latest(): ?Article {}
}
`,
		"/p/app/Http/Show.php": `<?php

namespace App\Http;

use App\Models\Article;

class Show
{
    /** @param Article|\App\Models\Article $post */
    public function run(Article $post) { return \App\Models\Article::class . 'Post' . PostX::class; }
}
`,
	})
}

func TestRenameFilesImportsWhatTheNamespaceNoLongerGives(t *testing.T) {
	got := renameFiles(t, map[string]string{
		"/p/app/Models/Post.php":           "<?php\n\nnamespace App\\Models;\n\nclass Post extends Model\n{\n    use Concerns\\Dated;\n    public User $user;\n    public \\DateTime $at;\n    public Missing $m;\n    public function f(namespace\\User $u): self {}\n}\n",
		"/p/app/Models/Model.php":          "<?php\n\nnamespace App\\Models;\n\nclass Model {}\n",
		"/p/app/Models/User.php":           "<?php\n\nnamespace App\\Models;\n\nclass User\n{\n    public Post $a;\n    public Post $b;\n}\n",
		"/p/app/Models/Concerns/Dated.php": "<?php\n\nnamespace App\\Models\\Concerns;\n\ntrait Dated {}\n",
	}, "/p/app/Models/Post.php", "/p/app/Blog/Post.php")
	wantFiles(t, got, map[string]string{
		"/p/app/Models/Post.php": "<?php\n\nnamespace App\\Blog;\nuse App\\Models\\Model;\nuse App\\Models\\User;\n\nclass Post extends Model\n{\n    use \\App\\Models\\Concerns\\Dated;\n    public User $user;\n    public \\DateTime $at;\n    public Missing $m;\n    public function f(\\App\\Models\\User $u): self {}\n}\n",
		"/p/app/Models/User.php": "<?php\n\nnamespace App\\Models;\nuse App\\Blog\\Post;\n\nclass User\n{\n    public Post $a;\n    public Post $b;\n}\n",
	})
}

func TestRenameFilesKeepsNamesThatWouldClash(t *testing.T) {
	got := renameFiles(t, map[string]string{
		"/p/app/Models/Post.php": "<?php\nnamespace App\\Models;\nclass Post {}\n",
		"/p/app/Lib/Article.php": "<?php\nnamespace App\\Lib;\nclass Article {}\n",
		// Another import already has the new name.
		"/p/app/A.php": "<?php\nnamespace App;\nuse App\\Models\\Post;\nuse App\\Lib\\Article;\nnew Post(); new Article();\n",
		// An alias stays what the code uses.
		"/p/app/B.php": "<?php\nnamespace App;\nuse App\\Models\\Post as P;\nnew P();\n",
		// A sibling moved away, and the file declares the name.
		"/p/app/Models/C.php": "<?php\nnamespace App\\Models;\nclass Article { public Post $p; }\n",
		// A same-namespace class has the new name.
		"/p/app/Lib/D.php": "<?php\nnamespace App\\Lib;\nuse App\\Models\\Post;\nfunction f(Post $p, Article $a) {}\n",
	}, "/p/app/Models/Post.php", "/p/app/Blog/Article.php")
	wantFiles(t, got, map[string]string{
		"/p/app/Models/Post.php": "<?php\nnamespace App\\Blog;\nclass Article {}\n",
		"/p/app/A.php":           "<?php\nnamespace App;\nuse App\\Blog\\Article as Post;\nuse App\\Lib\\Article;\nnew Post(); new Article();\n",
		"/p/app/B.php":           "<?php\nnamespace App;\nuse App\\Blog\\Article as P;\nnew P();\n",
		"/p/app/Models/C.php":    "<?php\nnamespace App\\Models;\nclass Article { public \\App\\Blog\\Article $p; }\n",
		"/p/app/Lib/D.php":       "<?php\nnamespace App\\Lib;\nuse App\\Blog\\Article as Post;\nfunction f(Post $p, Article $a) {}\n",
	})
}

func TestRenameFilesRealiasesTheFilesOwnImportOfTheNewName(t *testing.T) {
	got := renameFiles(t, map[string]string{
		"/p/app/Models/Post.php":  "<?php\nnamespace App\\Models;\nuse App\\Lib\\{Entry as Article, Tag};\nuse App\\Lib\\BaseArticle;\nclass Post extends Article\n{\n    /** @var Article|Article\\Sub */\n    public Tag|BaseArticle|Post $x;\n}\n",
		"/p/app/Lib/Entry.php":    "<?php\nnamespace App\\Lib;\nclass Entry {}\n",
		"/p/app/Models/Plain.php": "<?php\nnamespace App\\Models;\nuse App\\Lib\\Entry;\nclass Plain extends Entry {}\n",
	}, "/p/app/Models/Post.php", "/p/app/Models/Article.php", "/p/app/Models/Plain.php", "/p/app/Blog/Entry.php")
	wantFiles(t, got, map[string]string{
		"/p/app/Models/Post.php":  "<?php\nnamespace App\\Models;\nuse App\\Lib\\{Entry as BaseBaseArticle, Tag};\nuse App\\Lib\\BaseArticle;\nclass Article extends BaseBaseArticle\n{\n    /** @var BaseBaseArticle|BaseBaseArticle\\Sub */\n    public Tag|BaseArticle|Article $x;\n}\n",
		"/p/app/Models/Plain.php": "<?php\nnamespace App\\Blog;\nuse App\\Lib\\Entry as BaseEntry;\nclass Entry extends BaseEntry {}\n",
	})
}

func TestRenameFilesRewritesGroupedImports(t *testing.T) {
	sources := map[string]string{
		"/p/app/Models/Post.php": "<?php\nnamespace App\\Models;\nclass Post {}\n",
		"/p/app/Models/Tag.php":  "<?php\nnamespace App\\Models;\nclass Tag {}\n",
		"/p/app/A.php":           "<?php\nnamespace App;\nuse App\\Models\\{Post, Tag as T};\nnew Post(); new T();\n",
		"/p/app/B.php":           "<?php\nnamespace App;\nuse App\\Models\\{\n    Post as P,\n    Tag,\n    function tagged,\n};\n",
		"/p/app/C.php":           "<?php\nnamespace App;\nuse App\\Models\\{Post};\nuse App\\Models\\Tag, App\\Models\\Post as Q;\n",
	}
	wantFiles(t, renameFiles(t, sources, "/p/app/Models/Post.php", "/p/app/Models/Blog/Entry.php"), map[string]string{
		"/p/app/Models/Post.php": "<?php\nnamespace App\\Models\\Blog;\nclass Entry {}\n",
		"/p/app/A.php":           "<?php\nnamespace App;\nuse App\\Models\\{Blog\\Entry, Tag as T};\nnew Entry(); new T();\n",
		"/p/app/B.php":           "<?php\nnamespace App;\nuse App\\Models\\{\n    Blog\\Entry as P,\n    Tag,\n    function tagged,\n};\n",
		"/p/app/C.php":           "<?php\nnamespace App;\nuse App\\Models\\{Blog\\Entry};\nuse App\\Models\\Tag, App\\Models\\Blog\\Entry as Q;\n",
	})
	wantFiles(t, renameFiles(t, sources, "/p/app/Models/Post.php", "/p/app/Blog/Post.php"), map[string]string{
		"/p/app/Models/Post.php": "<?php\nnamespace App\\Blog;\nclass Post {}\n",
		"/p/app/A.php":           "<?php\nnamespace App;\nuse App\\Models\\{Tag as T};\nuse App\\Blog\\Post;\nnew Post(); new T();\n",
		"/p/app/B.php":           "<?php\nnamespace App;\nuse App\\Models\\{\n    Tag,\n    function tagged,\n};\nuse App\\Blog\\Post as P;\n",
		"/p/app/C.php":           "<?php\nnamespace App;\nuse App\\Blog\\Post;\nuse App\\Models\\Tag, App\\Blog\\Post as Q;\n",
	})
}

func TestRenameFilesMovesAFolder(t *testing.T) {
	got := renameFiles(t, map[string]string{
		"/p/app/Models/Post.php":     "<?php\nnamespace App\\Models;\nclass Post { public User $u; public Sub\\Tag $t; }\n",
		"/p/app/Models/User.php":     "<?php\nnamespace App\\Models;\nclass User {}\n",
		"/p/app/Models/Sub/Tag.php":  "<?php\nnamespace App\\Models\\Sub;\nuse App\\Models\\User;\nclass Tag extends User {}\n",
		"/p/app/Models/helpers.php":  "<?php\nfunction helper() {}\n",
		"/p/app/ModelsOther/Not.php": "<?php\nnamespace App\\ModelsOther;\nclass Not {}\n",
		"/p/app/A.php":               "<?php\nnamespace App;\nuse App\\Models;\nnew Models\\Post(); new Models\\Sub\\Tag();\n",
		"/p/app/B.php":               "<?php\nnamespace App;\nnew Models\\Post();\n",
	}, "/p/app/Models", "/p/app/Entities")
	wantFiles(t, got, map[string]string{
		"/p/app/Models/Post.php":    "<?php\nnamespace App\\Entities;\nclass Post { public User $u; public Sub\\Tag $t; }\n",
		"/p/app/Models/User.php":    "<?php\nnamespace App\\Entities;\nclass User {}\n",
		"/p/app/Models/Sub/Tag.php": "<?php\nnamespace App\\Entities\\Sub;\nuse App\\Entities\\User;\nclass Tag extends User {}\n",
		"/p/app/A.php":              "<?php\nnamespace App;\nuse App\\Models;\nnew \\App\\Entities\\Post(); new \\App\\Entities\\Sub\\Tag();\n",
		"/p/app/B.php":              "<?php\nnamespace App;\nnew Entities\\Post();\n",
	})
}

func TestRenameFilesRenamesInTemplates(t *testing.T) {
	template := "@use('App\\Models\\Post')\n<p>{{ \\App\\Models\\Post::count() }} {{ App\\Models\\Post::first() }}</p>\n"
	post := "<?php\nnamespace App\\Models;\nclass Post {}\n"
	a, _ := setupRenameAnalyzer(map[string]string{"file:///p/app/Models/Post.php": post})
	a.index.AddTemplateFile("file:///p/v/a.blade.php")
	a.index.AddTemplateFile("file:///p/v/gone.blade.php")
	edit := a.RenameFiles(context.Background(), []protocol.FileRename{{OldURI: "file:///p/app/Models/Post.php", NewURI: "file:///p/app/Models/Item.php"}}, appAutoload,
		func(uri string) string { return map[string]string{"file:///p/v/a.blade.php": template}[uri] })
	if edit == nil {
		t.Fatal("expected edits")
	}
	want := "@use('App\\Models\\Item')\n<p>{{ \\App\\Models\\Item::count() }} {{ App\\Models\\Item::first() }}</p>\n"
	if got := applyEdits(template, edit.Changes["file:///p/v/a.blade.php"]); got != want {
		t.Errorf("template =\n%s\nwant\n%s", got, want)
	}
}

func TestRenameFilesRenamesUseDirectives(t *testing.T) {
	from := symbols.PathToURI("/p/app/Models/Post.php")
	for name, c := range map[string]struct{ to, template, want string }{
		"alias": {
			"/p/app/Models/Item.php",
			"@use('App\\Models\\Post', 'P')\n{{ P::x() }}\n",
			"@use('App\\Models\\Item', 'P')\n{{ P::x() }}\n",
		},
		"alias, moved": {
			"/p/app/Blog/Item.php",
			"@use(\"\\App\\Models\\Post\", \"P\")\n{{ P::x() }}\n",
			"@use(\"\\App\\Blog\\Item\", \"P\")\n{{ P::x() }}\n",
		},
		"new name taken": {
			"/p/app/Models/Item.php",
			"@use('Other\\Item')\n@use('App\\Models\\Post')\n{{ Post::x() }}{{ Item::x() }}\n",
			"@use('Other\\Item')\n@use('App\\Models\\Item', 'Post')\n{{ Post::x() }}{{ Item::x() }}\n",
		},
		"group": {
			"/p/app/Models/Item.php",
			"@use('App\\Models\\{Post, Tag}')\n{{ Post::x() }}{{ Tag::x() }}\n",
			"@use('App\\Models\\{Item, Tag}')\n{{ Item::x() }}{{ Tag::x() }}\n",
		},
		"alias in a group": {
			"/p/app/Models/Item.php",
			"@use('App\\Models\\{Post as P, Tag}')\n{{ P::x() }}\n",
			"@use('App\\Models\\{Item as P, Tag}')\n{{ P::x() }}\n",
		},
		"new name taken in a group": {
			"/p/app/Models/Item.php",
			"@use('App\\{Models\\Post, Other\\Item}')\n{{ Post::x() }}\n",
			"@use('App\\{Models\\Item as Post, Other\\Item}')\n{{ Post::x() }}\n",
		},
		"moved out of a group": {
			"/p/app/Blog/Post.php",
			"@use('App\\Models\\{Post, Tag}')\n{{ Post::x() }}{{ Tag::x() }}\n",
			"@use('App\\Models\\{Tag}')\n@use('App\\Blog\\Post')\n{{ Post::x() }}{{ Tag::x() }}\n",
		},
		"moved out of a group over several lines": {
			"/p/app/Blog/Item.php",
			"@use(\"\\App\\Models\\{\n    Post as P,\n    Tag\n}\")\n{{ P::x() }}\n",
			"@use(\"\\App\\Models\\{\n    Tag,\n}\")\n@use(\"App\\Blog\\Item\", \"P\")\n{{ P::x() }}\n",
		},
		"PHP block": {
			"/p/app/Blog/Item.php",
			"@php\nuse Other\\Item;\nuse App\\Models\\{Post, Tag};\n@endphp\n{{ Post::x() }}\n",
			"@php\nuse Other\\Item;\nuse App\\Models\\{Tag};\nuse App\\Blog\\Item as Post;\n@endphp\n{{ Post::x() }}\n",
		},
		"the only one of a group": {
			"/p/app/Blog/Post.php",
			"@use('App\\Models\\{Post}')\n{{ Post::x() }}\n",
			"@use('App\\Blog\\Post')\n{{ Post::x() }}\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			a, _ := setupRenameAnalyzer(map[string]string{from: "<?php\nnamespace App\\Models;\nclass Post {}\n"})
			a.index.AddTemplateFile("file:///p/v/a.blade.php")
			edit := a.RenameFiles(context.Background(), []protocol.FileRename{{OldURI: from, NewURI: symbols.PathToURI(c.to)}}, appAutoload,
				func(uri string) string { return map[string]string{"file:///p/v/a.blade.php": c.template}[uri] })
			if edit == nil {
				t.Fatal("expected edits")
			}
			if got := applyEdits(c.template, edit.Changes["file:///p/v/a.blade.php"]); got != c.want {
				t.Errorf("template =\n%s\nwant\n%s", got, c.want)
			}
		})
	}
}

func TestRenameFilesKeepsToTheTextOfATemplate(t *testing.T) {
	// The PHP @can compiles to names Gate itself; the view names it once.
	const from, view = "file:///p/auth/Gate.php", "file:///p/v/a.blade.php"
	template := "{{ \\Illuminate\\Contracts\\Auth\\Access\\Gate::x() }}\n@can('view', $post) yes @endcan\n"
	want := "{{ \\Illuminate\\Contracts\\Auth\\Access\\Door::x() }}\n@can('view', $post) yes @endcan\n"
	a, _ := setupRenameAnalyzer(map[string]string{from: "<?php\nnamespace Illuminate\\Contracts\\Auth\\Access;\ninterface Gate {}\n"})
	a.index.AddTemplateFile(view)
	edit := a.RenameFiles(context.Background(), []protocol.FileRename{{OldURI: from, NewURI: "file:///p/auth/Door.php"}},
		[]composer.AutoloadEntry{{Namespace: `Illuminate\Contracts\Auth\Access`, Path: "/p/auth"}},
		func(uri string) string { return map[string]string{view: template}[uri] })
	if edit == nil {
		t.Fatal("expected edits")
	}
	if got := applyEdits(template, edit.Changes[view]); got != want || len(edit.Changes[view]) != 1 {
		t.Errorf("template =\n%s\nwant\n%s\nedits %+v", got, want, edit.Changes[view])
	}
}

func TestRenameFilesLeavesOtherFilesAlone(t *testing.T) {
	class := "<?php\nnamespace App\\Models;\nclass Post {}\n"
	cases := map[string]struct{ src, from, to string }{
		"outside PSR-4":             {"<?php\nnamespace App\\Models;\nclass Post {}\n", "/p/lib/Post.php", "/p/lib/Item.php"},
		"moved out of PSR-4":        {class, "/p/app/Models/Post.php", "/p/lib/Post.php"},
		"namespace not its path's":  {"<?php\nnamespace Other;\nclass Post {}\n", "/p/app/Models/Post.php", "/p/app/Models/Item.php"},
		"class not named as file":   {"<?php\nnamespace App\\Models;\nclass Other {}\n", "/p/app/Models/Post.php", "/p/app/Models/Item.php"},
		"no class":                  {"<?php\nreturn [];\n", "/p/app/Models/Post.php", "/p/app/Models/Item.php"},
		"new name not a class name": {class, "/p/app/Models/Post.php", "/p/app/Models/Post.copy.php"},
		"reserved class name":       {class, "/p/app/Models/Post.php", "/p/app/Models/List.php"},
		"folder not a namespace":    {class, "/p/app/Models/Post.php", "/p/app/my-models/Post.php"},
		"no longer PHP":             {class, "/p/app/Models/Post.php", "/p/app/Models/Post.txt"},
		"unchanged":                 {class, "/p/app/Models/Post.php", "/p/app/Models/Post.php"},
		"not indexed":               {class, "/p/app/Models/Gone.php", "/p/app/Models/Item.php"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			path := c.from
			if name == "not indexed" {
				path = "/p/app/Models/Post.php"
			}
			wantFiles(t, renameFiles(t, map[string]string{path: c.src, "/p/app/Use.php": "<?php\nnew \\App\\Models\\Post();\n"}, c.from, c.to), nil)
		})
	}
	a, _ := setupRenameAnalyzer(nil)
	for _, r := range []protocol.FileRename{{OldURI: "untitled:a", NewURI: "file:///p/app/A.php"}, {OldURI: "file:///p/app/A.php", NewURI: "untitled:a"}} {
		if edit := a.RenameFiles(context.Background(), []protocol.FileRename{r}, appAutoload, nil); edit != nil {
			t.Errorf("edits for %+v = %+v", r, edit)
		}
	}
}

func TestRenameFilesRenamesEveryKindOfType(t *testing.T) {
	for _, kind := range []string{"interface", "trait", "enum", "abstract class"} {
		got := renameFiles(t, map[string]string{"/p/app/Post.php": "<?php\nnamespace App;\n" + kind + " Post {}\n"}, "/p/app/Post.php", "/p/app/Item.php")
		wantFiles(t, got, map[string]string{"/p/app/Post.php": "<?php\nnamespace App;\n" + kind + " Item {}\n"})
	}
}

func TestRenameFilesNeverEditsVendorFiles(t *testing.T) {
	a, _ := setupRenameAnalyzer(map[string]string{"file:///p/app/Models/Post.php": "<?php\nnamespace App\\Models;\nclass Post {}\n"})
	a.index.IndexFileWithSource("file:///p/vendor/x/V.php", "<?php\nnew \\App\\Models\\Post();\n", symbols.SourceVendor)
	reader := func(uri string) string {
		if uri == "file:///p/vendor/x/V.php" {
			return "<?php\nnew \\App\\Models\\Post();\n"
		}
		return ""
	}
	renames := []protocol.FileRename{{OldURI: "file:///p/app/Models/Post.php", NewURI: "file:///p/app/Models/Item.php"}}
	edit := a.RenameFiles(context.Background(), renames, appAutoload, reader)
	if edit == nil || len(edit.Changes) != 1 || edit.Changes["file:///p/app/Models/Post.php"] == nil {
		t.Errorf("edit = %+v, want only Post.php", edit)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if edit := a.RenameFiles(ctx, renames, appAutoload, reader); edit != nil {
		t.Errorf("a cancelled rename returned %+v", edit)
	}
}

func TestRenameFilesReadsEachNamespaceBlock(t *testing.T) {
	got := renameFiles(t, map[string]string{
		"/p/app/Models/Post.php": "<?php\nnamespace App\\Models;\nclass Post {}\n",
		"/p/two.php":             "<?php\nnamespace App\\Models {\n    new Post();\n}\nnamespace B {\n    use App\\Models\\Post;\n    new Post();\n}\nnamespace {\n    new App\\Models\\Post(); new Post();\n}\n",
	}, "/p/app/Models/Post.php", "/p/app/Blog/Item.php")
	wantFiles(t, got, map[string]string{
		"/p/app/Models/Post.php": "<?php\nnamespace App\\Blog;\nclass Item {}\n",
		"/p/two.php":             "<?php\nnamespace App\\Models {\nuse App\\Blog\\Item;\n\n    new Item();\n}\nnamespace B {\n    use App\\Blog\\Item;\n    new Item();\n}\nnamespace {\n    new App\\Blog\\Item(); new Post();\n}\n",
	})
}
