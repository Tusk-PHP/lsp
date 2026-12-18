package completion

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/framework/laravel"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const membersFixture = `<?php
namespace App;

/** @mixin Helper */
class Service {
    public function run(): void {}
    public static function make(): static {}
    public $state;
}

class Helper {
    public function assist(): void {}
}

enum Status: string {
    case Active = 'active';
    const DEFAULT = self::Active;
    public static function fromLabel(string $l): self {}
}
`

func TestMemberAccessCallBeforeParentheses(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///app/Service.php", membersFixture)
	p := NewProvider(idx, nil, "")

	// With ( already after the cursor, only the name is inserted.
	items := itemsByLabel(itemsAtMarker(p, "file:///t.php", "<?php\nfunction f(\\App\\Service $s) {\n    $s->ru|();\n}\n"))
	if run := items["run"]; run.InsertText != "run" || run.InsertTextFormat != 0 {
		t.Errorf("run before ( = %+v, want the bare name", run)
	}
	items = itemsByLabel(itemsAtMarker(p, "file:///t.php", "<?php\nfunction f(\\App\\Service $s) {\n    $s->|\n}\n"))
	if run := items["run"]; run.InsertText != "run($0)" || run.InsertTextFormat != 2 {
		t.Errorf("run = %+v, want a call snippet", run)
	}
	// @mixin Helper brings in Helper's members after the class's own.
	if _, ok := items["assist"]; !ok {
		t.Errorf("@mixin member assist missing from %v", items)
	}
	if state := items["state"]; state.Kind != protocol.CompletionItemKindProperty {
		t.Errorf("state = %+v, want a property", state)
	}

	items = itemsByLabel(itemsAtMarker(p, "file:///t.php", "<?php\n\\App\\Service::ma|();\n"))
	if mk := items["make"]; mk.InsertText != "make" || mk.Kind != protocol.CompletionItemKindMethod {
		t.Errorf("static make before ( = %+v, want the bare name", mk)
	}
}

func TestStaticAccessOnAnEnum(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///app/Service.php", membersFixture)
	p := NewProvider(idx, nil, "")
	items := itemsByLabel(itemsAtMarker(p, "file:///t.php", "<?php\n\\App\\Status::|\n"))
	for label, kind := range map[string]protocol.CompletionItemKind{
		"Active":    protocol.CompletionItemKindEnumMember,
		"DEFAULT":   protocol.CompletionItemKindConstant,
		"fromLabel": protocol.CompletionItemKindMethod,
	} {
		if got, ok := items[label]; !ok || got.Kind != kind {
			t.Errorf("Status::%s = %+v (present %v), want kind %v", label, got, ok, kind)
		}
	}
}

func TestStaticAccessOnAnUnknownReceiver(t *testing.T) {
	p := NewProvider(symbols.NewIndex(), nil, "")
	if items := itemsAtMarker(p, "file:///t.php", "<?php\n$x = 1;\n$x::|\n"); len(items) != 0 {
		t.Errorf("$x:: on an int offered %v", items)
	}
}

func TestObjectShapeMemberCompletion(t *testing.T) {
	p := NewProvider(symbols.NewIndex(), nil, "")
	src := "<?php\n/** @param object{name: string, age?: int} $person */\nfunction f($person) {\n    $person->|\n}\n"
	items := itemsByLabel(itemsAtMarker(p, "file:///t.php", src))
	if len(items) != 2 {
		t.Fatalf("object shape offered %v", items)
	}
	if name := items["name"]; name.Kind != protocol.CompletionItemKindProperty || name.Detail != "string" {
		t.Errorf("name = %+v", name)
	}
	if age := items["age"]; age.Detail != "int" {
		t.Errorf("age = %+v", age)
	}
}

func TestEloquentScopeItems(t *testing.T) {
	idx := symbols.NewIndex()
	idx.SetCallForwards(laravel.CallForwards())
	idx.SetScopeConventions(laravel.ScopeConventions())
	idx.IndexFile("file:///vendor/Model.php", `<?php
namespace Illuminate\Database\Eloquent;
abstract class Model {
    /** @return \Illuminate\Database\Eloquent\Builder<static> */
    public static function query() {}
}
`)
	idx.IndexFile("file:///vendor/Builder.php", `<?php
namespace Illuminate\Database\Eloquent;
/** @template TModel */
class Builder {
    public function where($column, $value = null): static { return $this; }
}
`)
	idx.IndexFile("file:///app/Models/Post.php", `<?php
namespace App\Models;
use Illuminate\Database\Eloquent\Builder;
use Illuminate\Database\Eloquent\Model;
class Post extends Model {
    /** Only posts that are out. */
    public function scopePublished(Builder $query): void {}
}
`)
	p := NewProvider(idx, nil, "laravel")

	for name, src := range map[string]string{
		"builder": "<?php\nuse App\\Models\\Post;\nPost::query()->|\n",
		"static":  "<?php\nuse App\\Models\\Post;\nPost::|\n",
	} {
		items := itemsByLabel(itemsAtMarker(p, "file:///t.php", src))
		sc, ok := items["published"]
		if !ok {
			t.Errorf("%s: scope published missing from %v", name, items)
			continue
		}
		if sc.Kind != protocol.CompletionItemKindMethod || sc.InsertText != "published($0)" || sc.InsertTextFormat != 2 || sc.Documentation != "Only posts that are out." {
			t.Errorf("%s: published = %+v", name, sc)
		}
	}

	items := itemsByLabel(itemsAtMarker(p, "file:///t.php", "<?php\nuse App\\Models\\Post;\nPost::query()->pub|();\n"))
	if sc := items["published"]; sc.InsertText != "published" {
		t.Errorf("published before ( = %+v, want the bare name", sc)
	}
}

func TestExtractClassBefore(t *testing.T) {
	for _, tc := range []struct{ prefix, op, want string }{
		{`$x = \App\User::`, "::", `\App\User`},
		{"User ::", "::", "User"},
		{"Foo::", "::", "Foo"},
		{"no operator", "::", ""},
	} {
		if got := extractClassBefore(tc.prefix, tc.op); got != tc.want {
			t.Errorf("extractClassBefore(%q) = %q, want %q", tc.prefix, got, tc.want)
		}
	}
}
