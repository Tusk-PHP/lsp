package laravel

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/token"
)

const widgetVendor = `<?php
namespace Filament\Widgets;
abstract class Widget extends \Livewire\Component {
    protected string $view;
    public function render() { return view($this->view, $this->getViewData()); }
}
`

// A Filament widget or page names its view in its `$view` property, and the
// parent's render() renders it.
func TestAViewIsRenderedByTheClassWhoseViewPropertyNamesIt(t *testing.T) {
	widget := "file:///app/app/Filament/Widgets/Stats.php"
	src := `<?php
namespace App\Filament\Widgets;
use Filament\Widgets\Widget;
class Stats extends Widget
{
    protected string $view = 'filament.widgets.stats';
    public int $total = 0;
    public function rows(): array { $view = 'filament.widgets.local'; return []; }
    public function more(): array { static $view = 'filament.widgets.static'; return []; }
}
class Older extends Widget { protected static string $view = "filament.widgets.older"; }
class Dynamic extends Widget { protected string $view = 'filament.' . self::NAME, $other = 'x'; }
class Plain { public $view = 'filament.widgets.plain'; }
function free() { $view = 'filament.widgets.free'; }
`
	idx := symbols.NewIndex()
	idx.IndexFile("file:///app/vendor/livewire/livewire/src/Component.php", livewireVendor)
	idx.IndexFile("file:///app/vendor/filament/widgets/src/Widget.php", widgetVendor)
	idx.IndexFile(widget, src)
	data := NewViewData("/app")
	data.IndexFile(widget, src)
	types := &ViewTypes{Index: idx, Data: data, Resolver: resolve.NewEngine(idx).Resolver, Read: func(string) string { return "" }}
	for name, this := range map[string]string{
		"stats":  `App\Filament\Widgets\Stats`,
		"older":  `App\Filament\Widgets\Older`,
		"plain":  "",
		"local":  "",
		"static": "",
		"free":   "",
	} {
		in := types.For("file:///app/resources/views/filament/widgets/" + name + ".blade.php")
		if in.This != this {
			t.Errorf("%s: $this is %q, want %q", name, in.This, this)
		}
		if rendered := data.RenderedFrom("filament.widgets." + name); (name == "stats" || name == "older" || name == "plain") && in.Complete {
			t.Errorf("%s: the data render() passes isn't known in full (rendered %v)", name, rendered)
		}
	}
	in := types.For("file:///app/resources/views/filament/widgets/stats.blade.php")
	if !in.ThisOnly || typeOf(in, "total") != "int" {
		t.Errorf("stats: only=%v total=%q", in.ThisOnly, typeOf(in, "total"))
	}
	if got := data.ViewOf(widget, `App\Filament\Widgets\Stats`); got != "filament.widgets.stats" {
		t.Errorf("view of the widget: %q", got)
	}
}

func TestViewNameProperty(t *testing.T) {
	src := `<?php
class Stats {
    protected string $view = 'widgets.stats', $title = 'widgets.title';
    protected static ?string $views = 'widgets.others';
    public function f() { $view = 'widgets.local'; new class { public $view = "widgets.inner"; }; }
    public $made = 'x' . 'widgets.made';
}
$view = 'widgets.global';
`
	file := parser.ParseFile(src, token.Latest)
	for _, name := range []string{"stats", "title", "others", "local", "inner", "made", "global"} {
		want := ""
		if name == "stats" || name == "inner" {
			want = "widgets." + name
		}
		got, ok := ViewNameProperty(file, uint32(strings.Index(src, "widgets."+name)+3))
		if got != want || ok != (want != "") {
			t.Errorf("%s: got %q, %v", name, got, ok)
		}
	}
	if _, ok := ViewNameProperty(file, uint32(strings.Index(src, "$view"))); ok {
		t.Error("the property's name isn't its view")
	}
	if _, ok := ViewNameProperty(nil, 0); ok {
		t.Error("no file has no property")
	}
}
