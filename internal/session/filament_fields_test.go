package session

import (
	"slices"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/workspace"
)

const filamentFieldStubs = `<?php
namespace Filament\Support\Concerns { trait EvaluatesClosures {} }
namespace Filament\Schemas\Components {
    abstract class Component {
        use \Filament\Support\Concerns\EvaluatesClosures;
        public static function make(?string $name = null): static {}
        public function afterStateUpdated(?\Closure $callback): static {}
        public function schema(array $components): static {}
    }
    class Section extends Component {}
}
namespace Filament\Forms\Components {
    class Field extends \Filament\Schemas\Components\Component {}
    class TextInput extends Field {}
    class Repeater extends Field {}
}
namespace Filament\Schemas\Components\Utilities {
    class Get { public function __invoke(string $path = ''): mixed {} }
    class Set { public function __invoke(string $path, mixed $state): mixed {} }
}
`

func filamentSession(t *testing.T) *Session {
	t.Helper()
	ws := workspace.New(workspace.Options{RootPath: t.TempDir(), Framework: "laravel"})
	ws.Index.IndexFile("file:///vendor/filament/stubs.php", filamentFieldStubs)
	return New(ws, Options{})
}

// The path given to $get() and $set() completes with the names of the form
// fields made in the file, after any ../ steps out of a repeater, and goes
// to the field's make() call. A layout component's heading is not a field.
func TestFilamentGetAndSetFieldNames(t *testing.T) {
	s := filamentSession(t)
	const uri = "file:///app/Filament/TimesheetForm.php"
	src := `<?php
namespace App\Filament;
use Filament\Forms\Components\Repeater;
use Filament\Forms\Components\TextInput;
use Filament\Schemas\Components\Section;
use Filament\Schemas\Components\Utilities\Get;
class TimesheetForm {
    public static function configure() {
        Section::make('Details')->schema([
            TextInput::make('hours'),
            TextInput::make('hourly_rate'),
            Repeater::make('lines')->schema([
                TextInput::make('amount')->afterStateUpdated(function ($get, $set) {
                    $set('../../total_cost', $get('../../hours'));
                }),
            ]),
            TextInput::make('total_cost')->afterStateUpdated(fn (Get $get) => $get('ho')),
        ]);
    }
}
`
	labels := func(marker string) []string {
		var out []string
		for _, item := range s.Completion().GetCompletions(uri, src, position(t, src, marker, true)) {
			out = append(out, item.Label)
		}
		return out
	}
	if got := labels("$get('ho"); !slices.Equal(got, []string{"hours", "hourly_rate"}) {
		t.Errorf("$get('ho| = %v, want the fields starting with ho", got)
	}
	if got := labels("$set('../../"); !slices.Equal(got, []string{"hours", "hourly_rate", "lines", "amount", "total_cost"}) {
		t.Errorf("$set('../../| = %v, want every field and not the section", got)
	}

	loc := s.Analyzer().FindDefinition(uri, src, position(t, src, "../../hours", true))
	want := position(t, src, "'hours'", false)
	if loc == nil || loc.URI != uri || loc.Range.Start != want {
		t.Errorf("definition of $get('../../hours') = %+v, want make('hours') at %+v", loc, want)
	}
	if loc := s.Analyzer().FindDefinition(uri, src, position(t, src, "../../total_cost", true)); loc == nil || loc.Range.Start != position(t, src, "'total_cost'", false) {
		t.Errorf("definition of $set('../../total_cost') = %+v", loc)
	}
}
