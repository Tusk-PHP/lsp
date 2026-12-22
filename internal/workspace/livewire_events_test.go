package workspace

import (
	"io"
	"log"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/framework/livewire"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

const voltTasks = "<?php\nuse function Livewire\\Volt\\{state, computed};\nstate(['count' => 0]);\n$add = fn () => $this->count++;\n$total = computed(fn (): int => 3);\n?>\n<a @click=\"$dispatch('saved')\"></a>\n"

func voltApp(t *testing.T, files map[string]string) (string, *Bootstrapped) {
	t.Helper()
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"composer.json":                            `{"require": {"php": "^8.2"}}`,
		"app/Component.php":                        "<?php\nnamespace Livewire;\nabstract class Component {}\n",
		"app/Volt.php":                             "<?php\nnamespace Livewire\\Volt;\nabstract class Component extends \\Livewire\\Component {}\n",
		"app/Livewire/Bell.php":                    "<?php\nnamespace App\\Livewire;\nclass Bell extends \\Livewire\\Component { #[\\Livewire\\Attributes\\On('saved')] public function ring() {} }\n",
		"resources/views/livewire/tasks.blade.php": voltTasks,
	})
	writeFiles(t, root, files)
	profile, _ := ResolveBuiltinProfileWithConfig(root, "", 0, nil, nil)
	ws := New(Options{RootPath: root, Framework: "laravel", Logger: log.New(io.Discard, "", 0), BuiltinProfile: profile})
	ws.IndexWorkspace()
	ws.AnalyzeModelClasses()
	return root, ws
}

func members(ws *Bootstrapped, uri string) string {
	class := ws.Index.Lookup(livewire.ViewComponent(ws.Index, uri))
	if class == nil {
		return ""
	}
	var names []string
	for _, m := range class.Children {
		names = append(names, m.Name)
	}
	return strings.Join(names, " ")
}

// A Volt component written with functions is a class from the first pass on,
// and follows its view.
func TestVoltComponentFollowsItsView(t *testing.T) {
	root, ws := voltApp(t, nil)
	uri := symbols.PathToURI(filepath.Join(root, "resources/views/livewire/tasks.blade.php"))
	if got := members(ws, uri); got != "$count add total $total" {
		t.Fatalf("after indexing: %q", got)
	}
	ws.IndexFile(uri, strings.Replace(voltTasks, "$add", "$more", 1))
	if got := members(ws, uri); got != "$count more total $total" {
		t.Errorf("after an edit: %q", got)
	}
	ws.IndexFile(uri, "<p></p>")
	if got := members(ws, uri); got != "" {
		t.Errorf("once it's a plain view: %q", got)
	}
	ws.IndexFile(uri, voltTasks)
	ws.RemoveFile(uri)
	if got := members(ws, uri); got != "" {
		t.Errorf("once deleted: %q", got)
	}
}

// Reading a view again under another version of PHP keeps what it stands for.
func TestVoltComponentOutlivesAChangeOfGrammar(t *testing.T) {
	root, ws := voltApp(t, nil)
	uri := symbols.PathToURI(filepath.Join(root, "resources/views/livewire/tasks.blade.php"))
	writeFiles(t, root, map[string]string{"composer.json": `{"require": {"php": "7.4.*"}}`})
	refreshPaths(t, ws, root, "composer.json")
	if ws.ReparseForGrammars() == 0 {
		t.Fatal("nothing was read again")
	}
	if got := members(ws, uri); got != "$count add total $total" {
		t.Errorf("members: %q", got)
	}
}

// The index of events holds both sides, and forgets a deleted file's.
func TestLivewireEventsFollowTheFiles(t *testing.T) {
	root, ws := voltApp(t, nil)
	view, bell := filepath.Join(root, "resources/views/livewire/tasks.blade.php"), filepath.Join(root, "app/Livewire/Bell.php")
	views := &livewire.Views{Index: ws.Index, Events: ws.LivewireEvents, Component: func(string) (string, bool) { return "", false }}
	at := symbols.PathToURI(view)
	pos := positionOf(voltTasks, "saved")
	target, ok := views.EventAt(at, voltTasks, pos)
	if !ok || len(target.Listeners) != 1 || target.Listeners[0].URI != symbols.PathToURI(bell) || len(target.Dispatches) != 1 {
		t.Fatalf("%v %+v", ok, target)
	}
	ws.RemoveFile(symbols.PathToURI(bell))
	if target, _ = views.EventAt(at, voltTasks, pos); len(target.Listeners) != 0 || len(target.Dispatches) != 1 {
		t.Errorf("without the listener: %+v", target)
	}
}

func positionOf(src, needle string) (pos textpos.Position) {
	before := src[:strings.Index(src, needle)]
	pos.Line = strings.Count(before, "\n")
	pos.Character = len(before) - 1 - strings.LastIndex(before, "\n")
	return pos
}
