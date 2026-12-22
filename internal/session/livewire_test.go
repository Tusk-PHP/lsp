package session

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// Completion, hover, definition, signature help and diagnostics answer a
// Livewire view's `wire:` attributes from one component.
func TestLivewireAttributesThroughTheSession(t *testing.T) {
	root := t.TempDir()
	const view = `<div><button wire:click="save(1)"></button><input wire:model="titel"></div>`
	for rel, content := range map[string]string{
		"artisan":                        "",
		"composer.json":                  `{"require": {"laravel/framework": "^12.0", "livewire/livewire": "^4.0"}, "autoload": {"psr-4": {"App\\": "app/"}}}`,
		"vendor/composer/installed.json": `{"packages": [{"name": "livewire/livewire", "install-path": "../livewire/livewire", "autoload": {"psr-4": {"Livewire\\": "src/"}}}]}`,
		"vendor/livewire/livewire/src/Component.php": "<?php\nnamespace Livewire;\nabstract class Component {}\n",
		"app/Livewire/Editor.php":                    "<?php\nnamespace App\\Livewire;\nclass Editor extends \\Livewire\\Component {\n    public string $title = '';\n    public function save(int $id): void {}\n}\n",
		"resources/views/livewire/editor.blade.php":  view,
		"resources/views/components/menu.blade.php":  `<div x-data="{ close() {} }">{{ $slot }}</div>`,
	} {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Open(t.Context(), root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	uri := symbols.PathToURI(filepath.Join(root, "resources", "views", "livewire", "editor.blade.php"))
	at := textpos.Position{Character: strings.Index(view, "save") + 2}
	if items, ok := s.Completion().GetLivewireCompletions(uri, view, at); !ok || len(items) == 0 || items[0].Label != "save" {
		t.Errorf("completion: %+v", items)
	}
	if h, ok := s.Hover().GetLivewireHover(uri, view, at); !ok || !strings.Contains(h.Contents.Value, "int $id") {
		t.Errorf("hover: %+v", h)
	}
	if locs, ok := s.Analyzer().FindLivewireDefinition(uri, view, at); !ok || len(locs) != 1 || !strings.HasSuffix(locs[0].URI, "app/Livewire/Editor.php") {
		t.Errorf("definition: %+v", locs)
	}
	if help, ok := s.Analyzer().GetLivewireSignatureHelp(uri, view, textpos.Position{Character: strings.Index(view, "1")}); !ok || help.Signatures[0].Label != "save(int $id): void" {
		t.Errorf("signature help: %+v", help)
	}
	found := s.Analyze(uri, view)
	if len(found) != 1 || found[0].Code != "invalid-wire-model" {
		t.Errorf("diagnostics: %+v", found)
	}
	// The project's Blade components say what they define for Alpine.
	inMenu := `<x-menu><a wire:click="close()"></a><a wire:click="closed()"></a></x-menu>`
	if found := s.Analyze(uri, inMenu); len(found) != 1 || !strings.Contains(found[0].Message, "`closed`") {
		t.Errorf("inside a component with an x-data: %+v", found)
	}
}

// The Laravel fixture's pages are Livewire 4 single-file components, named by
// its routes and by each other.
func TestLivewireComponentsOfTheLaravelFixture(t *testing.T) {
	root, err := filepath.Abs("../../testdata/laravel")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "vendor", "livewire", "livewire")); err != nil {
		t.Skip("testdata/laravel/vendor isn't installed")
	}
	s, err := Open(t.Context(), root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	routes := filepath.Join(root, "routes", "settings.php")
	src, err := os.ReadFile(routes)
	if err != nil {
		t.Fatal(err)
	}
	for i, line := range strings.Split(string(src), "\n") {
		for _, page := range []string{"profile", "appearance", "security"} {
			at := strings.Index(line, "'pages::settings."+page+"'")
			if at < 0 {
				continue
			}
			loc := s.Analyzer().FindDefinition(symbols.PathToURI(routes), string(src), textpos.Position{Line: i, Character: at + 3})
			want := symbols.PathToURI(filepath.Join(root, "resources", "views", "pages", "settings", "⚡"+page+".blade.php"))
			if loc == nil || loc.URI != want {
				t.Errorf("%s: %+v", page, loc)
			}
		}
	}
	// One page opens another's modal, which tells it when it's done.
	settings := filepath.Join(root, "resources", "views", "pages", "settings")
	security, modal := filepath.Join(settings, "⚡security.blade.php"), filepath.Join(settings, "⚡two-factor-setup-modal.blade.php")
	for _, tt := range []struct {
		from, needle, to string
		places           int
	}{
		{security, "$dispatch('start-two-factor-setup", modal, 1},
		{security, "On('two-factor-enabled", modal, 2},
		{modal, "On('start-two-factor-setup", security, 1},
		{modal, "dispatch('two-factor-enabled", security, 1},
	} {
		src, err := os.ReadFile(tt.from)
		if err != nil {
			t.Fatal(err)
		}
		before := string(src[:strings.Index(string(src), tt.needle)+len(tt.needle)])
		pos := textpos.Position{Line: strings.Count(before, "\n"), Character: len(before) - 1 - strings.LastIndex(before, "\n")}
		locs, ok := s.Analyzer().FindLivewireDefinition(symbols.PathToURI(tt.from), string(src), pos)
		if !ok || len(locs) != tt.places || locs[0].URI != symbols.PathToURI(tt.to) {
			t.Errorf("%s: %+v", tt.needle, locs)
		}
	}
	const uri = "file:///x.blade.php"
	items, _ := s.Completion().GetLivewireCompletions(uri, "<livewire:pages::settings.", textpos.Position{Character: len("<livewire:pages::settings.")})
	var names []string
	for _, item := range items {
		names = append(names, strings.TrimPrefix(item.Label, "pages::settings."))
	}
	if got := strings.Join(names, " "); got != "appearance delete-user-form delete-user-modal profile security two-factor-setup-modal two-factor.recovery-codes" {
		t.Errorf("names: %s", got)
	}
	codes := func(view string) (out []string) {
		for _, d := range s.Analyze(uri, view) {
			out = append(out, d.Code)
		}
		return out
	}
	if got := codes(`<livewire:pages::settings.profile />`); len(got) != 0 {
		t.Errorf("a component that exists: %v", got)
	}
	if got := codes(`<livewire:nothing-here />`); len(got) != 1 || got[0] != "unknown-component" {
		t.Errorf("one that doesn't: %v", got)
	}
}

// livewireProject opens an app with Livewire, Volt and files.
func livewireProject(t *testing.T, files map[string]string) (string, *Session) {
	t.Helper()
	root := t.TempDir()
	all := map[string]string{
		"artisan":                        "",
		"composer.json":                  `{"require": {"laravel/framework": "^12.0", "livewire/livewire": "^3.6", "livewire/volt": "^1.7"}, "autoload": {"psr-4": {"App\\": "app/"}}}`,
		"vendor/composer/installed.json": `{"packages": [{"name": "livewire/livewire", "install-path": "../livewire/livewire", "autoload": {"psr-4": {"Livewire\\": "src/"}}}, {"name": "livewire/volt", "install-path": "../livewire/volt", "autoload": {"psr-4": {"Livewire\\Volt\\": "src/"}, "files": ["functions.php"]}}]}`,
		"vendor/livewire/livewire/src/Component.php":     "<?php\nnamespace Livewire;\nabstract class Component {}\n",
		"vendor/livewire/livewire/src/Attributes/On.php": "<?php\nnamespace Livewire\\Attributes;\n#[\\Attribute]\nclass On {}\n",
		"vendor/livewire/livewire/src/Bell.php":          "<?php\nnamespace Livewire;\nclass Bell extends Component { #[Attributes\\On('rang')] public function ring() {} }\n",
		"vendor/livewire/volt/src/Component.php":         "<?php\nnamespace Livewire\\Volt;\nabstract class Component extends \\Livewire\\Component {}\n",
		"vendor/livewire/volt/functions.php":             "<?php\nnamespace Livewire\\Volt;\nfunction state(mixed ...$properties) {}\nfunction on(\\Closure|array|string ...$listeners): void {}\n",
		"app/Providers/VoltServiceProvider.php":          "<?php\nnamespace App\\Providers;\nuse Illuminate\\Support\\ServiceProvider;\nuse Livewire\\Volt\\Volt;\nclass VoltServiceProvider extends ServiceProvider { public function boot(): void { Volt::mount([resource_path('views/livewire'), resource_path('views/pages')]); } }\n",
	}
	maps.Copy(all, files)
	for rel, content := range all {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Open(t.Context(), root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	return root, s
}

// The hover on a component names the view its class renders: the one its
// render() names, or the one Livewire gives it.
func TestLivewireComponentsViewThroughTheSession(t *testing.T) {
	_, s := livewireProject(t, map[string]string{
		"app/Livewire/Named.php":                   "<?php\nnamespace App\\Livewire;\nclass Named extends \\Livewire\\Component { public function render() { return view('other.place'); } }\n",
		"app/Livewire/Usual.php":                   "<?php\nnamespace App\\Livewire;\nclass Usual extends \\Livewire\\Component {}\n",
		"app/Livewire/Lost.php":                    "<?php\nnamespace App\\Livewire;\nclass Lost extends \\Livewire\\Component { public function render() { return view('no.such'); } }\n",
		"resources/views/other/place.blade.php":    "<p></p>",
		"resources/views/livewire/usual.blade.php": "<p></p>",
	})
	for name, want := range map[string]string{"named": "View `resources/views/other/place.blade.php`", "usual": "View `resources/views/livewire/usual.blade.php`", "lost": ""} {
		h, ok := s.Hover().GetLivewireHover("file:///x.blade.php", "<livewire:"+name+" />", textpos.Position{Character: len("<livewire:") + 1})
		if !ok || !strings.Contains(h.Contents.Value, want) || want == "" && strings.Contains(h.Contents.Value, "View `") {
			t.Errorf("%s: %+v", name, h)
		}
	}
}

// Events link a class, a view and a package's component, and a Volt component
// answers as a single-file one does.
func TestLivewireEventsAndVoltThroughTheSession(t *testing.T) {
	const tasks = "<?php\nuse function Livewire\\Volt\\{state, on};\nstate(['count' => 0]);\n$add = fn (int $by) => $this->count += $by;\non(['saved' => fn () => $this->count++]);\n?>\n<a wire:click=\"add(1), $dispatch('rang')\">{{ $count }}</a>\n"
	root, s := livewireProject(t, map[string]string{
		"app/Livewire/Editor.php":                  "<?php\nnamespace App\\Livewire;\nclass Editor extends \\Livewire\\Component { public function save() { $this->dispatch('saved'); } }\n",
		"resources/views/livewire/tasks.blade.php": tasks,
		"routes/web.php":                           "<?php\nuse Livewire\\Volt\\Volt;\nVolt::route('/tasks', 'tasks')->name('tasks');\n",
	})
	uri := func(rel string) string { return symbols.PathToURI(filepath.Join(root, filepath.FromSlash(rel))) }
	view := uri("resources/views/livewire/tasks.blade.php")
	at := func(needle string) textpos.Position {
		before := tasks[:strings.Index(tasks, needle)]
		return textpos.Position{Line: strings.Count(before, "\n"), Character: len(before) - strings.LastIndex(before, "\n")}
	}
	definition := func(needle, want string, line int) {
		t.Helper()
		locs, ok := s.Analyzer().FindLivewireDefinition(view, tasks, at(needle))
		if !ok || len(locs) != 1 || locs[0].URI != uri(want) || locs[0].Range.Start.Line != line {
			t.Errorf("%s: %+v", needle, locs)
		}
	}
	definition("rang')", "vendor/livewire/livewire/src/Bell.php", 2)
	definition("saved'", "app/Livewire/Editor.php", 2)
	definition("add(1)", "resources/views/livewire/tasks.blade.php", 3)
	if found := s.Analyze(view, tasks); len(found) != 0 {
		t.Errorf("diagnostics: %+v", found)
	}
	const other = "<livewire:tasks />"
	if locs, ok := s.Analyzer().FindLivewireDefinition(uri("x.blade.php"), other, textpos.Position{Character: 12}); !ok || len(locs) != 1 || locs[0].URI != view {
		t.Errorf("a Volt component's tag: %+v", locs)
	}
	routes, err := os.ReadFile(filepath.Join(root, "routes", "web.php"))
	if err != nil {
		t.Fatal(err)
	}
	if loc := s.Analyzer().FindDefinition(uri("routes/web.php"), string(routes), textpos.Position{Line: 2, Character: len("Volt::route('/tasks', 'ta")}); loc == nil || loc.URI != view {
		t.Errorf("Volt::route(): %+v", loc)
	}
}
