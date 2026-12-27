package laravel

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/lsp/internal/types"
	"github.com/Tusk-PHP/parser/token"
)

// filamentStubs is the part of Filament the closure typing reads.
var filamentStubs = map[string]string{
	"vendor/filament/EvaluatesClosures.php": `<?php
namespace Filament\Support\Concerns;
trait EvaluatesClosures {}`,
	"vendor/filament/Component.php": `<?php
namespace Filament\Schemas\Components;
use Filament\Support\Concerns\EvaluatesClosures;
abstract class Component {
    use EvaluatesClosures;
    public static function make(string $name): static {}
    public function afterStateUpdated(?\Closure $callback): static {}
    public function visible(bool|\Closure $condition): static {}
}`,
	"vendor/filament/Fields.php": `<?php
namespace Filament\Forms\Components;
class TextInput extends \Filament\Schemas\Components\Component {}
class Toggle extends \Filament\Schemas\Components\Component {}`,
	"vendor/filament/Utilities.php": `<?php
namespace Filament\Schemas\Components\Utilities;
class Get { public function __invoke(string $path = ''): mixed {} }
class Set { public function __invoke(string $path, mixed $state): mixed {} }`,
	"vendor/filament/TextColumn.php": `<?php
namespace Filament\Tables\Columns;
use Filament\Support\Concerns\EvaluatesClosures;
class TextColumn {
    use EvaluatesClosures;
    public static function make(string $name): static {}
    public function getStateUsing(mixed $callback): static {}
}`,
	"vendor/filament/Resource.php": `<?php
namespace Filament\Resources;
abstract class Resource { protected static ?string $model = null; }`,
	"vendor/filament/RelationManager.php": `<?php
namespace Filament\Resources\RelationManagers;
class RelationManager extends \Livewire\Component { protected static string $relationship; }`,
	"vendor/livewire/Component.php": `<?php
namespace Livewire;
abstract class Component {}`,
	"vendor/laravel/Model.php": `<?php
namespace Illuminate\Database\Eloquent;
abstract class Model {}`,
	"app/Models/Customer.php": `<?php
namespace App\Models;
class Customer extends \Illuminate\Database\Eloquent\Model {
    public function payments(): \Illuminate\Database\Eloquent\Relations\HasMany {}
}`,
	"app/Models/Payment.php": `<?php
namespace App\Models;
class Payment extends \Illuminate\Database\Eloquent\Model {}`,
	"app/Filament/Resources/Customers/CustomerResource.php": `<?php
namespace App\Filament\Resources\Customers;
use App\Models\Customer;
use Filament\Resources\Resource;
class CustomerResource extends Resource {
    protected static ?string $model = Customer::class;
}`,
}

func filamentProject(t *testing.T, extra map[string]string) (*resolve.Engine, string) {
	t.Helper()
	root := t.TempDir()
	idx := symbols.NewIndex()
	files := map[string]string{}
	for k, v := range filamentStubs {
		files[k] = v
	}
	for k, v := range extra {
		files[k] = v
	}
	for rel, src := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		writeFile(t, path, src)
		idx.IndexFile(symbols.PathToURI(path), src)
	}
	// The relation property the model analysis adds.
	idx.AddVirtualMember(`App\Models\Customer`, &symbols.Symbol{Name: "$payments", Kind: symbols.KindProperty, Flags: symbols.FlagVirtual,
		Type: types.Share(`Illuminate\Database\Eloquent\Collection<int, App\Models\Payment>`), DocComment: "payments" + RelationDocSuffix})
	e := resolve.NewEngine(idx)
	e.ClosureParam = FilamentClosureParam
	return e, root
}

// closureParamType resolves the variable named at the first `$name` after marker in src.
func closureParamType(t *testing.T, e *resolve.Engine, src, marker, name string) string {
	t.Helper()
	at := strings.Index(src, marker)
	if at < 0 {
		t.Fatalf("no %q in source", marker)
	}
	off := at + strings.Index(src[at:], name) + len(name)
	pos := textpos.Position{Line: strings.Count(src[:off], "\n"), Character: off - strings.LastIndex(src[:off], "\n") - 1}
	file := parser.ParseFile(src, token.Latest)
	return e.Resolver().ResolveVariableTypeTyped(name, strings.Split(src, "\n"), pos, file).String()
}

func TestFilamentInjectedClosureParams(t *testing.T) {
	const table = `<?php
namespace App\Filament\Resources\Customers\Tables;
use Filament\Tables\Columns\TextColumn;
use Filament\Forms\Components\TextInput;
use Filament\Forms\Components\Toggle;
class CustomersTable {
    public static function configure() {
        TextColumn::make('country')->getStateUsing(fn ($record) => $record);
        TextInput::make('hours')->afterStateUpdated(function ($get, $set, $component, $state) {});
        Toggle::make('active')->afterStateUpdated(fn ($state) => $state);
        TextInput::make('total')->afterStateUpdated(fn (\App\Models\Payment $record) => $record);
        TextInput::make('total')->afterStateUpdated(fn ($livewire) => $livewire);
    }
}`
	e, _ := filamentProject(t, map[string]string{"app/Filament/Resources/Customers/Tables/CustomersTable.php": table})
	for _, c := range []struct{ marker, name, want string }{
		{"getStateUsing", "$record", `App\Models\Customer`},
		{"function ($get", "$get", `Filament\Schemas\Components\Utilities\Get`},
		{"function ($get", "$set", `Filament\Schemas\Components\Utilities\Set`},
		{"function ($get", "$component", `Filament\Forms\Components\TextInput`},
		{"function ($get", "$state", ``}, // a text field's state could be anything
		{"Toggle::make", "$state", `bool`},
		{"Payment $record", "$record", `App\Models\Payment`}, // a declared type wins
		{"$livewire", "$livewire", ``},                       // not written in a Livewire class
	} {
		if got := closureParamType(t, e, table, c.marker, c.name); got != c.want {
			t.Errorf("%s after %q = %q, want %q", c.name, c.marker, got, c.want)
		}
	}
}

func TestFilamentRelationManagerRecordIsTheRelatedModel(t *testing.T) {
	const manager = `<?php
namespace App\Filament\Resources\Customers\RelationManagers;
use Filament\Resources\RelationManagers\RelationManager;
use Filament\Tables\Columns\TextColumn;
class PaymentsRelationManager extends RelationManager {
    protected static string $relationship = 'payments';
    public function table() {
        TextColumn::make('amount')->getStateUsing(fn ($record, $livewire) => $record);
    }
}`
	e, _ := filamentProject(t, map[string]string{"app/Filament/Resources/Customers/RelationManagers/PaymentsRelationManager.php": manager})
	if got := closureParamType(t, e, manager, "getStateUsing", "$livewire"); got != `App\Filament\Resources\Customers\RelationManagers\PaymentsRelationManager` {
		t.Errorf("$livewire = %q", got)
	}
	if got := closureParamType(t, e, manager, "getStateUsing", "$record"); got != `App\Models\Payment` {
		t.Errorf("$record = %q, want the related model", got)
	}
}

func TestClosuresOutsideFilamentAreNotInjected(t *testing.T) {
	const src = `<?php
namespace App;
class Other { public function each(mixed $callback) {} }
function f(Other $o) { $o->each(fn ($record, $get) => $record); }`
	e, _ := filamentProject(t, map[string]string{"app/Other.php": src})
	for _, name := range []string{"$record", "$get"} {
		if got := closureParamType(t, e, src, "each(fn", name); got != "" {
			t.Errorf("%s = %q outside Filament", name, got)
		}
	}
}

// Pages whose $resource name each other, or a page rather than a resource,
// lead nowhere: no type, and no endless lookup.
func TestFilamentPagesNamingEachOtherLeadNowhere(t *testing.T) {
	const pages = `<?php
namespace App\Filament\Pages;
use Filament\Tables\Columns\TextColumn;
class A extends \Filament\Resources\Pages\Page {
    protected static string $resource = B::class;
    public function table() { TextColumn::make('x')->getStateUsing(fn ($record) => $record); }
}
class B extends \Filament\Resources\Pages\Page {
    protected static string $resource = A::class;
}`
	e, _ := filamentProject(t, map[string]string{
		"vendor/filament/Page.php":     "<?php\nnamespace Filament\\Resources\\Pages;\nabstract class Page extends \\Livewire\\Component {}\n",
		"app/Filament/Pages/Pages.php": pages,
	})
	if got := closureParamType(t, e, pages, "getStateUsing", "$record"); got != "" {
		t.Errorf("$record = %q", got)
	}
}
