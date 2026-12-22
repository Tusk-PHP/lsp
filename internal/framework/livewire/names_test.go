package livewire

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const (
	namedClass = "<?php\nnamespace %s;\nclass %s extends \\Livewire\\Component {}\n"
	inlineView = "<?php\nuse Livewire\\Component;\nnew class extends Component { public string $size = ''; };\n?>\n"
)

// app is a project with a component of each kind, on disk and indexed.
func app(t testing.TB) (root string, v *Views) {
	t.Helper()
	root = t.TempDir()
	class := func(ns, name string) string {
		return strings.Replace(strings.Replace(namedClass, "%s", ns, 1), "%s", name, 1)
	}
	files := map[string]string{
		"vendor/livewire/livewire/src/Component.php":     "<?php\nnamespace Livewire;\nabstract class Component { public function mount() {} }\n",
		"vendor/livewire/livewire/src/Finder/Finder.php": "<?php\nnamespace Livewire\\Finder;\nclass Finder {}\n",
		"app/Models/Post.php":                            "<?php\nnamespace App\\Models;\nclass Post {}\n",
		"app/Livewire/Base.php":                          "<?php\nnamespace App\\Livewire;\nabstract class Base extends \\Livewire\\Component {}\n",
		"app/Livewire/HasOwner.php":                      "<?php\nnamespace App\\Livewire;\ntrait HasOwner { public function mountHasOwner(int $ownerId) {} public function mountOther(int $no) {} }\n",
		"app/Livewire/Comments/CommentSection.php": `<?php
namespace App\Livewire\Comments;
use App\Models\Post;
class CommentSection extends \App\Livewire\Base
{
    use \App\Livewire\HasOwner;
    /** What is commented. */
    public Post $commentable;
    public ?string $sortBy = null;
    public int $per_page = 10;
    protected string $secret = '';
    public static int $made = 0;
    public function mount(Post $commentable, bool $openAll = false): void {}
}
`,
		"app/Livewire/Users/Index.php":                            class(`App\Livewire\Users`, "Index"),
		"app/Livewire/Teams/Teams.php":                            class(`App\Livewire\Teams`, "Teams"),
		"app/Livewire/Helper.php":                                 "<?php\nnamespace App\\Livewire;\nclass Helper {}\n",
		"app/Widgets/Stats.php":                                   class(`App\Widgets`, "Stats"),
		"modules/Ui/Badge.php":                                    class(`Modules\Ui`, "Badge"),
		"resources/views/components/⚡menu.blade.php":              inlineView,
		"resources/views/components/plain.blade.php":              "<div></div>",
		"resources/views/components/posts/⚡index.blade.php":       inlineView,
		"resources/views/components/nav/⚡nav.blade.php":           inlineView,
		"resources/views/components/old/tabs.blade.php":           inlineView,
		"resources/views/components/⚡upload/upload.php":           strings.TrimSuffix(inlineView, "?>\n"),
		"resources/views/components/⚡upload/upload.blade.php":     "<div></div>",
		"resources/views/components/odd/⚡\uFE0Fvariant.blade.php": inlineView,
		"resources/views/pages/settings/⚡profile.blade.php":       inlineView,
		"resources/views/extra/thing.blade.php":                   inlineView,
	}
	write(t, root, files)
	idx := symbols.NewIndex()
	uri := func(rel string) string { return symbols.PathToURI(filepath.Join(root, filepath.FromSlash(rel))) }
	rels := make([]string, 0, len(files))
	for rel := range files {
		rels = append(rels, rel)
	}
	slices.Sort(rels)
	for _, rel := range rels {
		if text := files[rel]; strings.HasSuffix(rel, ".blade.php") {
			if class, ok := ClassSource(text); ok {
				idx.IndexFile(uri(rel), class)
			}
		} else {
			idx.IndexFile(uri(rel), text)
		}
	}
	idx.MarkReady()
	views := filepath.Join(root, "resources", "views")
	s := Sources{
		App:             filepath.Join(root, "app"),
		ClassNamespaces: []string{`App\Livewire`},
		Locations:       []string{filepath.Join(views, "components"), filepath.Join(views, "livewire")},
		Namespaces: map[string]Namespace{
			"pages": {Views: filepath.Join(views, "pages")},
			"ui":    {Classes: `Modules\Ui`},
		},
		Classes:  map[string]string{"stats-overview": `App\Widgets\Stats`, "gone": `App\Gone`},
		Files:    map[string]string{"thing": filepath.Join(views, "extra", "thing.blade.php"), "uploader": filepath.Join(views, "components", "⚡upload")},
		Complete: true,
	}
	return root, &Views{
		Index:     idx,
		Resolver:  resolve.NewEngine(idx).Resolver,
		Read:      func(uri string) string { return "" },
		Component: func(string) (string, bool) { return `App\Livewire\Comments\CommentSection`, true },
		Sources:   func() Sources { return s },
		View: func(class *symbols.Symbol) string {
			if class.Name == "CommentSection" {
				return uri("resources/views/livewire/comments/comment-section.blade.php")
			}
			return ""
		},
	}
}

func TestComponentsByName(t *testing.T) {
	root, v := app(t)
	for name, want := range map[string]string{
		"comments.comment-section":    "app/Livewire/Comments/CommentSection.php",
		"comments.comment_section":    "app/Livewire/Comments/CommentSection.php",
		"users":                       "app/Livewire/Users/Index.php",
		"users.index":                 "app/Livewire/Users/Index.php",
		"teams":                       "app/Livewire/Teams/Teams.php",
		"stats-overview":              "app/Widgets/Stats.php",
		"app.widgets.stats":           "app/Widgets/Stats.php",
		`App\Widgets\Stats`:           "app/Widgets/Stats.php",
		`\App\Widgets\Stats`:          "app/Widgets/Stats.php",
		"ui::badge":                   "modules/Ui/Badge.php",
		"menu":                        "resources/views/components/⚡menu.blade.php",
		"posts":                       "resources/views/components/posts/⚡index.blade.php",
		"nav":                         "resources/views/components/nav/⚡nav.blade.php",
		"old.tabs":                    "resources/views/components/old/tabs.blade.php",
		"upload":                      "resources/views/components/⚡upload/upload.php",
		"odd.variant":                 "resources/views/components/odd/⚡\uFE0Fvariant.blade.php",
		"pages::settings.profile":     "resources/views/pages/settings/⚡profile.blade.php",
		"thing":                       "resources/views/extra/thing.blade.php",
		"uploader":                    "resources/views/components/⚡upload/upload.php",
		"plain":                       "",
		"missing":                     "",
		"gone":                        "",
		"app.models.post":             "",
		"pages::missing":              "",
		"nowhere::menu":               "",
		"ui::":                        "",
		"":                            "",
		".":                           "",
		"menu.":                       "",
		"..menu":                      "",
		"../components/menu":          "",
		"settings.profile":            "",
		"comments/comment-section":    "",
		"pages::settings/../settings": "",
	} {
		got := v.component(v.Sources(), name)
		switch {
		case want == "" && got != nil:
			t.Errorf("%q is %s, want nothing", name, got.URI)
		case want != "" && (got == nil || got.URI != symbols.PathToURI(filepath.Join(root, filepath.FromSlash(want)))):
			t.Errorf("%q: %+v, want %s", name, got, want)
		}
	}
}

func TestComponentItems(t *testing.T) {
	_, v := app(t)
	details := map[string]string{}
	var names []string
	for _, item := range v.ComponentItems("") {
		names = append(names, item.Label)
		details[item.Label] = item.Detail
		if !item.Class || item.Insert != item.Label {
			t.Errorf("item: %+v", item)
		}
	}
	want := []string{"comments.comment-section", "menu", "nav", "odd.variant", "old.tabs", "pages::settings.profile", "posts", "stats-overview", "teams.teams", "thing", "ui::badge", "upload", "uploader", "users"}
	if !slices.Equal(names, want) {
		t.Errorf("names:\n got %q\nwant %q", names, want)
	}
	if got := details["comments.comment-section"]; got != `App\Livewire\Comments\CommentSection` {
		t.Errorf("a class: %q", got)
	}
	if got := details["menu"]; got != "resources/views/components/⚡menu.blade.php" {
		t.Errorf("a single-file component: %q", got)
	}
	if got := v.ComponentItems("pages::"); len(got) != 1 {
		t.Errorf("pages:: gives %+v", got)
	}
	// Each name offered leads back to a component.
	for _, name := range names {
		if v.component(v.Sources(), name) == nil {
			t.Errorf("%q is offered but not found", name)
		}
	}
	if got := (&Views{Index: v.Index}).ComponentItems(""); got != nil {
		t.Errorf("without sources: %+v", got)
	}
}

// A component's names come from the index, so they follow its files.
func TestComponentNamesFollowTheIndex(t *testing.T) {
	root, v := app(t)
	uri := symbols.PathToURI(filepath.Join(root, "resources", "views", "components", "⚡menu.blade.php"))
	v.Index.RemoveFile(uri)
	if v.component(v.Sources(), "menu") != nil || len(v.ComponentItems("menu")) != 0 {
		t.Error("a deleted component is still known")
	}
	added := symbols.PathToURI(filepath.Join(root, "app", "Livewire", "Added.php"))
	v.Index.IndexFile(added, strings.Replace(strings.Replace(namedClass, "%s", `App\Livewire`, 1), "%s", "Added", 1))
	if v.component(v.Sources(), "added") == nil || len(v.ComponentItems("added")) != 1 {
		t.Error("a new component isn't known")
	}
}

func TestReadConfigMergesTheAppsOverLivewires(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{
		"vendor/livewire/livewire/config/livewire.php": `<?php
return [
    'component_locations' => [resource_path('views/components')],
    'component_namespaces' => ['layouts' => resource_path('views/layouts'), 'pages' => resource_path('views/pages'), $x => resource_path('y'), 'odd' => storage_path('z')],
    'class_namespace' => 'App\\Livewire',
];
`,
		"config/livewire.php": "<?php\nreturn ['class_namespace' => 'App\\\\Wire'];\n",
	})
	views := filepath.Join(root, "resources", "views")
	c := ReadConfig(root)
	if c.ClassNamespace != `App\Wire` || !slices.Equal(c.Locations, []string{filepath.Join(views, "components")}) || !c.LocationsKnown {
		t.Errorf("merged: %+v", c)
	}
	if len(c.Namespaces) != 2 || c.Namespaces["pages"] != filepath.Join(views, "pages") {
		t.Errorf("component_namespaces: %+v", c.Namespaces)
	}
	s := c.Sources()
	if !slices.Equal(s.ClassNamespaces, []string{`App\Wire`}) || s.Namespaces["layouts"].Views != filepath.Join(views, "layouts") || s.Complete {
		t.Errorf("sources: %+v", s)
	}
	write(t, root, map[string]string{"config/livewire.php": "<?php\nreturn ['component_namespaces' => ['admin' => base_path('admin')]];\n"})
	if c := ReadConfig(root); len(c.Namespaces) != 1 || c.Namespaces["admin"] != filepath.Join(root, "admin") {
		t.Errorf("the app's namespaces replace Livewire's: %+v", c.Namespaces)
	}
}
