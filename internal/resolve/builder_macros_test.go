package resolve

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const builderMacrosSource = `<?php
namespace App;
/**
 * @template T
 */
class Builder {
    /** @return T */
    public function first() {}
}
/** @template T */
class Relation {
    /** @return T */
    public function first() {}
}
/**
 * @method static Builder<static> withTrashed(bool $withTrashed = true)
 * @method static Builder|Other onlyTrashed()
 * @method static static restoreOrCreate(array $attributes = [])
 * @method static int purge()
 */
trait SoftDeletes {
    public function restore(): bool {}
    public static function booted(): void {}
}
class Model {}
class Post extends Model { use SoftDeletes; }
class Reply extends Post {}
class Tag extends Model {
    /** Not a macro: the trait isn't used. */
    public static function withTrashed(): int {}
}
class Loose {
    /**
     * @param Builder<Post> $posts
     * @param Builder<Reply> $replies
     * @param Builder<Tag> $tags
     * @param Relation<Post> $relation
     */
    public function run(Builder $posts, Builder $replies, Builder $tags, Relation $relation): void {
        echo $posts; // here
    }
}
`

func builderMacrosFixture(t *testing.T) (*Resolver, ExprContext) {
	t.Helper()
	r, ctx := fixtureAt(t, builderMacrosSource, "here")
	conv := symbols.ScopeConvention{Prefix: "scope", MacroTraits: []string{`App\SoftDeletes`}}
	r.Index.SetScopeConventions(map[string]symbols.ScopeConvention{`App\Builder`: conv, `App\Relation`: conv})
	return r, ctx
}

func TestBuilderMacrosOfTheModelsTraitsAreTyped(t *testing.T) {
	r, ctx := builderMacrosFixture(t)
	for _, c := range []struct{ expr, want string }{
		{"$posts->withTrashed()", `App\Builder<App\Post>`},
		{"$posts->withTrashed()->first()", `App\Post`},
		{"$posts->onlyTrashed()->first()", `App\Post`},
		{"$replies->withTrashed()->first()", `App\Reply`},
		{"$relation->withTrashed()", `App\Relation<App\Post>`},
		{"$relation->onlyTrashed()->first()", `App\Post`},
		{"$posts->restoreOrCreate([])", `App\Post`},
		{"$relation->restoreOrCreate([])", `App\Post`},
		{"$posts->purge()", "int"},
		// Real methods of the trait belong to the model, not to its query.
		{"$posts->restore()", ""},
		{"$posts->booted()", ""},
		{"$posts->missing()", ""},
		{"$tags->withTrashed()", ""},
	} {
		if got := r.exprType(c.expr, ctx).FullString(); got != c.want {
			t.Errorf("%s = %q, want %q", c.expr, got, c.want)
		}
	}
}

func TestBuilderMacrosAreListedWithTheScopes(t *testing.T) {
	r, _ := builderMacrosFixture(t)
	names := func(model string) map[string]bool {
		out := map[string]bool{}
		for _, sc := range r.Scopes(ResolvedType{FQN: `App\Builder`, Params: []ResolvedType{{FQN: model}}}) {
			if out[sc.Name] {
				t.Errorf("%s is listed twice for %s", sc.Name, model)
			}
			out[sc.Name] = true
		}
		return out
	}
	got := names(`App\Post`)
	if len(got) != 4 || !got["withTrashed"] || !got["onlyTrashed"] || !got["restoreOrCreate"] || !got["purge"] {
		t.Errorf("Builder<Post> lists the trait's macros, got %v", got)
	}
	if got := names(`App\Tag`); len(got) != 0 {
		t.Errorf("a model without the trait has none, got %v", got)
	}
}
