package models

import (
	"strings"
	"testing"

	frameworklaravel "github.com/Tusk-PHP/lsp/internal/framework/laravel"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestEloquentAttributeAccessorTypes(t *testing.T) {
	const uri = "file:///app/Models/Order.php"
	const source = `<?php
namespace App\Models;

use App\Money;
use Carbon\Carbon;
use Illuminate\Database\Eloquent\Casts\Attribute;
use Illuminate\Database\Eloquent\Model;

class Order extends Model
{
    /** @return Attribute<int, never> */
    protected function count(): Attribute { return Attribute::make(get: fn () => 1); }

    /** @return \Illuminate\Database\Eloquent\Casts\Attribute<Money, Money> */
    protected function total(): Attribute { return Attribute::make(get: fn () => new Money()); }

    /** @return Attribute<?Discount, never> */
    protected function discount(): Attribute { return Attribute::make(get: fn () => null); }

    /** @return Attribute<\Illuminate\Support\Collection<int, Money>, never> */
    protected function payments(): Attribute { return Attribute::make(get: fn () => collect()); }

    /** @return Attribute */
    protected function title(): Attribute { return Attribute::make(get: fn (): string => ''); }

    protected function code(): Attribute { return Attribute::make(fn ($value): int => 1); }

    protected function paidAt(): Attribute
    {
        return new Attribute(get: function ($value): ?Carbon { return null; });
    }

    protected function shippedAt(): Attribute { return Attribute::get(fn (): Carbon => now()); }

    protected function secret(): Attribute { return Attribute::set(fn (string $value): string => $value); }

    protected function plain(): Attribute { return Attribute::make(get: fn ($value) => $value); }

    /** @return string */
    protected function label(): Attribute { return Attribute::make(get: fn () => ''); }

    abstract protected function nickname(): Attribute;

    protected function rating(): Attribute
    {
        $rating = Attribute::make(get: fn (): float => 1.0);
        return $rating;
    }

    protected function helper(): Attribute { return Helper::make(fn (): int => 1); }

    protected function flag(): Attribute { return Attribute::make(set: fn ($value): string => $value, get: fn (): bool => true); }
}
`
	idx := symbols.NewIndex()
	idx.IndexFile("file:///vendor/Model.php", reanalyzeBaseModel)
	idx.IndexFile(uri, source)
	AnalyzeModelFile(idx, "/", "laravel", uri, source, nil, nil, &DoctrineRepositories{})
	want := map[string]string{
		"count":      "int",
		"total":      `App\Money`,
		"discount":   `?App\Models\Discount`,
		"payments":   `Illuminate\Support\Collection<int, App\Money>`,
		"title":      "string",
		"code":       "int",
		"paid_at":    `?Carbon\Carbon`,
		"shipped_at": `Carbon\Carbon`,
		"secret":     "mixed",
		"plain":      "mixed",
		"label":      "string",
		"nickname":   "mixed",
		"rating":     "float",
		"helper":     "mixed",
		"flag":       "bool",
	}
	for name, typ := range want {
		sym := idx.Lookup(`App\Models\Order::$` + name)
		if sym == nil {
			t.Errorf("Order has no $%s", name)
			continue
		}
		if sym.Type.Text() != typ {
			t.Errorf("$%s: got %q, want %q", name, sym.Type.Text(), typ)
		}
	}
}

const accessorPost = `<?php
namespace App\Models;
use Illuminate\Database\Eloquent\Casts\Attribute;
use Illuminate\Database\Eloquent\Model;
class Post extends Model
{
    protected function fullText(): Attribute { return Attribute::make(get: fn (): string => ''); }
    protected function publishedAt(): Attribute { return Attribute::make(get: fn (): string => ''); }
    protected function sortKey(): Attribute { return Attribute::make(get: fn (): int => 1); }
    protected function title(): Attribute { return Attribute::make(get: fn (): string => ''); }
    public function getReadingTimeAttribute(): int { return 1; }
    public function getAuthorNameAttribute(): string { return ''; }
}
`

func TestAccessorsAreNamedInSnakeCase(t *testing.T) {
	const uri = "file:///app/Models/Post.php"
	idx := symbols.NewIndex()
	idx.IndexFile("file:///vendor/Model.php", reanalyzeBaseModel)
	idx.IndexFile(uri, accessorPost)
	AnalyzeModelFile(idx, "/", "laravel", uri, accessorPost, nil, nil, &DoctrineRepositories{})
	for name, typ := range map[string]string{"full_text": "string", "sort_key": "int", "title": "string", "reading_time": "int", "author_name": "string"} {
		if sym := idx.Lookup(`App\Models\Post::$` + name); sym == nil || sym.Type.Text() != typ {
			t.Errorf("$%s: got %+v, want a property of type %s", name, sym, typ)
		}
	}
	for _, name := range []string{"fullText", "sortKey", "readingTime"} {
		if sym := idx.Lookup(`App\Models\Post::$` + name); sym != nil {
			t.Errorf("$%s isn't the attribute's name, got %+v", name, sym)
		}
	}
	if sym := idx.Lookup(`App\Models\Post::$full_text`); sym != nil && (sym.Range.Start.Line != 6 || sym.DocComment != "Accessor from fullText()") {
		t.Errorf("$full_text leads to its accessor, got %+v", sym)
	}
}

func TestAnAccessorOverAColumnIsStillAColumn(t *testing.T) {
	const uri = "file:///app/Models/Post.php"
	idx := symbols.NewIndex()
	idx.IndexFile("file:///vendor/Model.php", reanalyzeBaseModel)
	idx.IndexFile(uri, accessorPost)
	schema := &Schema{Source: SchemaSourceLive, Tables: []SchemaTable{{Name: "posts", Columns: []SchemaColumn{
		{Name: "id", DataType: "bigint"}, {Name: "title", DataType: "varchar"}, {Name: "published_at", DataType: "timestamp"}, {Name: "reading_time", DataType: "int"},
	}}}}
	migrations := map[string]map[string]*MigrationColumn{"posts": {"sort_key": {Name: "sort_key", Type: "int"}}}
	for range 2 { // analysing the same file again changes nothing
		AnalyzeModelFile(idx, "/", "laravel", uri, accessorPost, schema, migrations, &DoctrineRepositories{})
		for name, column := range map[string]bool{"id": true, "title": true, "published_at": true, "reading_time": true, "sort_key": true, "full_text": false, "author_name": false} {
			sym := idx.Lookup(`App\Models\Post::$` + name)
			if sym == nil || frameworklaravel.IsColumnProperty(sym) != column || frameworklaravel.IsDBColumnProperty(sym) != column {
				t.Errorf("$%s: got %+v, want it a column: %v", name, sym, column)
			}
		}
		at := idx.Lookup(`App\Models\Post::$published_at`)
		if at == nil || at.Type.Text() != "string" || at.Range.Start.Line != 7 || strings.Count(at.DocComment, "column") != 1 {
			t.Errorf("$published_at keeps its accessor's type and place, got %+v", at)
		}
	}
}
