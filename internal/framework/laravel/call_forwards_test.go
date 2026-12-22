package laravel

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/token"
)

func TestEloquentCollectionsAreBuiltByTheModelsNewCollection(t *testing.T) {
	idx := symbols.NewIndex()
	idx.SetCollectionFactories(CollectionFactories())
	idx.IndexFile("file:///vendor/Collection.php", "<?php\nnamespace Illuminate\\Database\\Eloquent;\n/**\n * @template TKey\n * @template TModel\n */\nclass Collection {}\n")
	src := `<?php
namespace App\Models;
use Illuminate\Database\Eloquent\Collection;
/** @extends Collection<int, Post> */
class PostCollection extends Collection {}
class Post { public function newCollection(array $models = []): PostCollection {} }
class Shelf {
    /** @return Collection<int, Post> */
    public function posts() {}
}
`
	idx.IndexFile("file:///app/Models/Post.php", src)
	src += "(new Shelf())->posts();\n"
	file := parser.ParseFile(src, token.Latest)
	at := strings.LastIndex(src, "posts();")
	pos := textpos.Position{Line: strings.Count(src[:at], "\n"), Character: at - strings.LastIndexByte(src[:at], '\n') - 1}
	got := resolve.NewResolver(idx).CallTypeAt(src, pos, file).FQN
	if got != `App\Models\PostCollection` {
		t.Errorf("a model's collection = %q, want the class its newCollection() builds", got)
	}
}

func TestSoftDeletesMacrosKeepTheQueriedModel(t *testing.T) {
	idx := symbols.NewIndex()
	idx.SetCallForwards(CallForwards())
	idx.SetScopeConventions(ScopeConventions())
	idx.IndexFile("file:///vendor/Eloquent.php", `<?php
namespace Illuminate\Database\Eloquent;
class Model {}
/** @template TModel */
class Builder {
    /** @return TModel|null */
    public function first() {}
}
/**
 * @method static \Illuminate\Database\Eloquent\Builder<static> withTrashed(bool $withTrashed = true)
 * @method static \Illuminate\Database\Eloquent\Builder<static> onlyTrashed()
 * @method static \Illuminate\Database\Eloquent\Builder<static> withoutTrashed()
 * @method static static restoreOrCreate(array<string, mixed> $attributes = [], array<string, mixed> $values = [])
 */
trait SoftDeletes {}
`)
	idx.IndexFile("file:///vendor/Relations.php", `<?php
namespace Illuminate\Database\Eloquent\Relations;
/**
 * @template TRelatedModel
 * @template TDeclaringModel
 * @mixin \Illuminate\Database\Eloquent\Builder<TRelatedModel>
 */
abstract class Relation {}
/**
 * @template TRelatedModel
 * @template TDeclaringModel
 * @extends Relation<TRelatedModel, TDeclaringModel>
 */
class HasMany extends Relation {}
`)
	src := `<?php
namespace App\Models;
use Illuminate\Database\Eloquent\Builder;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\HasMany;
use Illuminate\Database\Eloquent\SoftDeletes;
class Post extends Model {
    use SoftDeletes;
    public function scopePublished($query): void {}
}
class Tag extends Model {}
class Shelf {
    /** @return Builder<Post> */
    public function posts() {}
    /** @return Builder<Tag> */
    public function tags() {}
    /** @return HasMany<Post, Shelf> */
    public function related() {}
}
`
	idx.IndexFile("file:///app/Models/Post.php", src)
	const hasMany = EloquentRelations + `HasMany<App\Models\Post, App\Models\Shelf>`
	for call, want := range map[string]string{
		"(new Shelf())->posts()->withTrashed()":             EloquentBuilder + `<App\Models\Post>`,
		"(new Shelf())->posts()->withTrashed()->first()":    `?App\Models\Post`,
		"(new Shelf())->posts()->onlyTrashed()->first()":    `?App\Models\Post`,
		"(new Shelf())->posts()->withoutTrashed()->first()": `?App\Models\Post`,
		"(new Shelf())->posts()->restoreOrCreate([])":       `App\Models\Post`,
		"Post::withTrashed()->first()":                      `?App\Models\Post`,
		"Post::restoreOrCreate([])":                         `App\Models\Post`,
		"(new Shelf())->related()->withTrashed()":           hasMany,
		"(new Shelf())->related()->withTrashed()->first()":  `?App\Models\Post`,
		"(new Shelf())->related()->published()":             hasMany,
		"(new Shelf())->tags()->withTrashed()":              "",
	} {
		source := src + call + ";\n"
		at := strings.LastIndex(source[:strings.LastIndex(source, "(")], ">") + 1
		if i := strings.LastIndex(source[:strings.LastIndex(source, "(")], "::") + 2; i > at {
			at = i
		}
		pos := textpos.Position{Line: strings.Count(source[:at], "\n"), Character: at - strings.LastIndexByte(source[:at], '\n') - 1}
		if got := resolve.NewResolver(idx).CallTypeAt(source, pos, parser.ParseFile(source, token.Latest)).String(); got != want {
			t.Errorf("%s = %q, want %q", call, got, want)
		}
	}
}
