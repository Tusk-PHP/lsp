package completion

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/models"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/parser/token"
)

func TestSoftDeletesMacrosFromLaravelsOwnSources(t *testing.T) {
	p := setupLaravelE2E(t)
	p.index.IndexFile("file:///app/Models/Post.php", `<?php
namespace App\Models;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\HasMany;
use Illuminate\Database\Eloquent\SoftDeletes;
class Post extends Model
{
    use SoftDeletes;
    /** @return HasMany<Post, $this> */
    public function replies(): HasMany { return $this->hasMany(Post::class); }
}
class Tag extends Model {}
`)
	models.AnalyzeEloquentModels(p.index, "", nil)

	preamble := "<?php\nuse App\\Models\\Post;\nuse App\\Models\\Tag;\n\n\n"
	file := parser.ParseFile(preamble, token.Latest)
	const builder = `Illuminate\Database\Eloquent\Builder<App\Models\Post>`
	for expr, want := range map[string]string{
		"Post::query()->withTrashed()":                       builder,
		"Post::query()->withTrashed()->first()":              `?App\Models\Post`,
		"Post::query()->withTrashed(false)->get()":           `Illuminate\Database\Eloquent\Collection<int, App\Models\Post>`,
		"Post::query()->onlyTrashed()->whereKey(1)->first()": `?App\Models\Post`,
		"Post::query()->withoutTrashed()->first()":           `?App\Models\Post`,
		"Post::query()->restoreOrCreate([])":                 `App\Models\Post`,
		"Post::query()->createOrRestore([])":                 `App\Models\Post`,
		"Post::withTrashed()->first()":                       `?App\Models\Post`,
		"(new Post)->replies()->withTrashed()->first()":      `?App\Models\Post`,
		"Tag::query()->withTrashed()":                        "",
	} {
		if got := p.exprTypeAt(expr, preamble, protocol.Position{Line: 4}, file).String(); got != want {
			t.Errorf("%s = %q, want %q", expr, got, want)
		}
	}

	items := itemsByLabel(itemsAtMarker(p, "file:///t.php", "<?php\nuse App\\Models\\Post;\nPost::query()->|\n"))
	for _, name := range []string{"withTrashed", "onlyTrashed", "withoutTrashed", "restoreOrCreate", "createOrRestore"} {
		if _, ok := items[name]; !ok {
			t.Errorf("Post::query()-> doesn't offer %s", name)
		}
	}
	items = itemsByLabel(itemsAtMarker(p, "file:///t.php", "<?php\nuse App\\Models\\Tag;\nTag::query()->|\n"))
	if _, ok := items["withTrashed"]; ok {
		t.Error("a model without SoftDeletes doesn't offer withTrashed")
	}
}
