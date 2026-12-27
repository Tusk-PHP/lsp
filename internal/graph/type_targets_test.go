package graph

import (
	"slices"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/types"
)

func TestTypeTargetsAreTheClassesATypeNames(t *testing.T) {
	for typ, want := range map[string][]string{
		"":                                   nil,
		"int|string|null":                    nil,
		`?App\Box`:                           {`App\Box`},
		`\App\Box`:                           {`App\Box`},
		`App\Box|App\Bag|null`:               {`App\Box`, `App\Bag`},
		`(App\Box&App\Marked)|Self`:          {`App\Box`, `App\Marked`},
		`App\Box[][]`:                        {`App\Box`},
		`App\Repo<int, App\Box|App\Bag>`:     {`App\Repo`, `App\Box`, `App\Bag`},
		`array{box: App\Box, 0: list<Item>}`: {`App\Box`, "list", "Item"},
		`callable(App\Box): App\Bag`:         nil,
		`'App\Box'|1`:                        nil,
	} {
		if got := typeTargets(types.Share(typ).Expr()); !slices.Equal(got, want) {
			t.Errorf("%s names %q, want %q", typ, got, want)
		}
	}
}
