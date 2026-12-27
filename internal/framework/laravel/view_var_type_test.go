package laravel

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/resolve"
)

func TestViewVarTypeWritesTheNamesOfItsParts(t *testing.T) {
	for typ, want := range map[string]string{
		"":                                     "",
		`App\Post`:                             `App\Post`,
		`?App\Post`:                            `App\Post`,
		`App\Post|App\Page|null`:               `App\Post|App\Page|null`,
		`Bag<int, App\Post>|Bag<App\Page>|int`: `Bag|int`,
	} {
		if got := viewVarType(resolve.ParseGenericType(typ)).Text(); got != want {
			t.Errorf("%q: got %q, want %q", typ, got, want)
		}
	}
}
