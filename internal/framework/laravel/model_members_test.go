package laravel

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestModelCounterpart(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///a.php", `<?php
namespace Illuminate\Database\Eloquent\Relations { abstract class Relation {} class HasMany extends Relation {} }
namespace Illuminate\Database\Eloquent\Casts { class Attribute {} }
namespace App {
use Illuminate\Database\Eloquent\Casts\Attribute;
use Illuminate\Database\Eloquent\Relations\HasMany;
/**
 * @property array $tags
 * @property int $width
 */
class Post {
    public function tags(): HasMany {}
    public function comments(): HasMany {}
    public function author() {}
    public function slug(): Attribute {}
    public function title(): Attribute {}
    public function fullName(): Attribute {}
    public function width(): int {}
    public function lone(): HasMany {}
    public $real;
    public function real(): HasMany {}
}
}
`)
	add := func(name, doc string) {
		idx.AddVirtualMember(`App\Post`, &symbols.Symbol{Name: "$" + name, FQN: `App\Post::$` + name, Kind: symbols.KindProperty,
			URI: "file:///a.php", Flags: symbols.FlagVirtual, DocComment: doc})
	}
	add("comments", "HasMany"+RelationDocSuffix)
	add("author", "BelongsTo"+RelationDocSuffix)
	add("slug", AccessorDocPrefix+"slug()")
	add("title", AccessorDocPrefix+"title()"+AccessorColumnDocSuffix)
	add("full_name", AccessorDocPrefix+"fullName()")
	add("email", DatabaseColumnDoc)

	for name, want := range map[string]string{
		"$tags": "tags", "tags": "$tags",
		"$comments": "comments", "comments": "$comments",
		"$author": "author", "author": "$author",
		"$slug": "slug", "slug": "$slug",
		"$title": "", "title": "", // the column keeps its name
		"$full_name": "", "fullName": "",
		"$width": "", "width": "",
		"$email": "", "lone": "",
		"$real": "", "real": "",
	} {
		sym := idx.Lookup(`App\Post::` + name)
		if sym == nil {
			t.Fatalf("%s isn't indexed", name)
		}
		got := ""
		if other := ModelCounterpart(idx, sym); other != nil {
			got = other.Name
		}
		if got != want {
			t.Errorf("counterpart of %s: got %q, want %q", name, got, want)
		}
	}
	if got := ModelCounterpart(idx, idx.Lookup(`App\Post`)); got != nil {
		t.Errorf("counterpart of a class: got %s", got.FQN)
	}
}
