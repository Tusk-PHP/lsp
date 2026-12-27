package livewire

import (
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const voltURI = "file:///app/resources/views/livewire/tasks.blade.php"

const voltView = `<?php

use App\Livewire\PostForm;
use App\Models\Task;
use function Livewire\Volt\{state, computed, mount, form, uses, usesPagination, action, protect, js, rules, on};

usesPagination()->usesFileUploads();
uses([App\Hears::class, \App\Sees::class]);
state('draft');
state('limit', 10);
state(['title' => '', 'tasks' => fn () => Task::all(), 'done'])->locked()->url(as: 'q')->locked();
state(count: 0)->type('int');
state(['task'])->type(Task::class)->reactive();
form(PostForm::class);
form(PostForm::class, 'other');
rules(['title' => 'required']);
mount(function (Task $first, int $size = 3) { $this->limit = $size; });

$add = function (string $title, ?Task $after = null): bool {
    return true;
};
$clear = fn () => $this->title = '';
$total = computed(fn (): int => 3)->persist();
$save = action(function () {})->renderless();
$guard = protect(fn () => 1);
$alert = js('alert(1)');
$number = 3;
$add = fn () => 1;
[$a, $b] = [1, 2];
on(['saved' => fn () => 1]);

?>

<div>{{ $title }}</div>
`

// volt indexes a view and returns the class it stands for.
func volt(t *testing.T, view string) (*symbols.Index, *symbols.Symbol) {
	t.Helper()
	idx := indexOf(t, map[string]string{
		"file:///app/vendor/livewire/livewire/src/Component.php": "<?php\nnamespace Livewire;\nabstract class Component {}\n",
		"file:///app/vendor/livewire/volt/src/Component.php":     "<?php\nnamespace Livewire\\Volt;\nabstract class Component extends \\Livewire\\Component {}\n",
	})
	class, block := FunctionalClass(voltURI, view)
	if class == nil {
		return idx, nil
	}
	if !strings.HasPrefix(view, block) || !strings.HasSuffix(strings.TrimSpace(block), "?>") {
		t.Errorf("the block: %q", block)
	}
	idx.IndexFile(voltURI, block)
	idx.DeclareClass(voltURI, class)
	AddMembers(idx, voltURI)
	return idx, componentClassIn(idx, voltURI)
}

func TestFunctionalVoltComponent(t *testing.T) {
	idx, class := volt(t, voltView)
	if class == nil || ViewComponent(idx, voltURI) != class.FQN || class.Range.Start.Line != 6 {
		t.Fatalf("the view's component: %+v", class)
	}
	lines := strings.Split(voltView, "\n")
	var got []string
	for _, m := range class.Children {
		text := m.Name
		if m.Visibility == symbols.VisibilityProtected {
			text = "protected " + text
		}
		if m.Kind == symbols.KindMethod {
			var params []string
			for _, p := range m.Params {
				params = append(params, strings.TrimSpace(p.Type.Text()+" "+p.Name))
			}
			text += "(" + strings.Join(params, ", ") + ")"
		}
		if typ := m.Type.Text() + m.ReturnType.Text(); typ != "" {
			text += ": " + typ
		}
		if m.Value() != "" {
			text += " = " + m.Value()
		}
		for _, a := range m.Attributes() {
			text += " #" + a.FQN[strings.LastIndex(a.FQN, `\`)+1:]
		}
		got = append(got, text)
		// It is where the view names it.
		at := lines[m.Range.Start.Line][m.Range.Start.Character:]
		if name := strings.TrimPrefix(m.Name, "$"); !strings.HasPrefix(strings.TrimPrefix(at, "'"), name) && !strings.HasPrefix(at, "PostForm::class") && name != "mount" && name != "total" {
			t.Errorf("%s is at %q", m.Name, at)
		}
	}
	want := []string{
		"$draft", "$limit = 10", "$title = '' #Locked #Url", "$tasks #Locked #Url", "$done #Locked #Url", "$count: int = 0",
		`$task: App\Models\Task #Reactive`, `$form: App\Livewire\PostForm`, `$other: App\Livewire\PostForm`,
		`mount(App\Models\Task $first, int $size)`, `add(string $title, ?App\Models\Task $after): bool`, "clear()", "total(): int #Computed", "save()", "protected guard()",
		"$total: int",
	}
	if !slices.Equal(got, want) {
		t.Errorf("members:\n got %s\nwant %s", strings.Join(got, "\n     "), strings.Join(want, "\n     "))
	}
	if got := idx.TraitsOf(class.FQN); !slices.Equal(got, []string{`Livewire\WithPagination`, `Livewire\WithFileUploads`, `App\Hears`, `App\Sees`, `Illuminate\Foundation\Auth\Access\AuthorizesRequests`}) {
		t.Errorf("traits: %v", got)
	}
}

func TestVoltComponentsThatAreAlikeAreTheirOwn(t *testing.T) {
	one, _ := FunctionalClass("file:///a.blade.php", voltView)
	two, _ := FunctionalClass("file:///b.blade.php", voltView)
	if one == nil || two == nil || one.FullName == two.FullName {
		t.Errorf("%+v %+v", one, two)
	}
}

func TestVoltFunctionsByTheirFullName(t *testing.T) {
	_, class := volt(t, "<?php\nuse function Livewire\\Volt\\state as property;\nproperty('a');\n\\Livewire\\Volt\\state('b');\nLivewire\\Volt\\uses(\\App\\Hears::class);\nstate('c');\nother('d');\n?>\n")
	if class == nil || len(class.Children) != 2 {
		t.Fatalf("%+v", class)
	}
}

func TestViewsThatAreNoFunctionalComponent(t *testing.T) {
	const imports = "use function Livewire\\Volt\\{state, computed, form, mount, uses};\n"
	for name, view := range map[string]string{
		"plain":            "<div></div>",
		"a class":          "<?php\nuse Livewire\\Volt\\Component;\nnew class extends Component {};\n?>\n",
		"mentioned only":   "<p>Livewire\\Volt</p>",
		"in the markup":    "<?php $a = 1; ?><p>Livewire\\Volt</p>",
		"nothing called":   "<?php\n" + imports + "$a = 1;\n?>",
		"a page of others": "<?php\n" + imports + "state('a');\n?>\n@volt('x')\n@endvolt",
		"no type":          "<?php\n" + imports + "state('a')->type('i}nt');\n?>",
	} {
		if class, _ := FunctionalClass(voltURI, view); class != nil {
			t.Errorf("%s: %+v", name, class)
		}
	}
	// What can't be read is left out.
	_, class := volt(t, "<?php\n"+imports+"state($x); state('a-b'); state([$y => 1, 'ok', ]); state('ok'); state('p', 1, 2)->type($z); form(); form($f); mount(); mount($m); uses($u); uses(); $v = computed($c); $$w = 1; $s = $this->x(); $f = foo(); ?>")
	var names []string
	for _, m := range class.Children {
		names = append(names, m.Name)
	}
	if got := strings.Join(names, " "); got != "$ok $p $form" {
		t.Errorf("members: %s", got)
	}
}

func TestVoltComponentIsNeverKnownInFull(t *testing.T) {
	idx, class := volt(t, voltView)
	if v := (&Views{Index: idx}); v.known(class.FQN, Component) {
		t.Error("Volt::mount() may add traits to it")
	}
}
