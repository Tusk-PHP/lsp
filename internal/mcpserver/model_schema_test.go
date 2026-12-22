package mcpserver

import (
	"slices"
	"testing"
)

func modelSchemaProject() map[string]string {
	files := migrationProject()
	files["composer.json"] = `{"autoload":{"psr-4":{"App\\":"app/"}}}`
	files["vendor/composer/installed.json"] = `{"packages": [{"name": "laravel/framework", "install-path": "../laravel/framework", "autoload": {"psr-4": {"Illuminate\\": "src/"}}}]}`
	files["vendor/laravel/framework/src/Database/Eloquent/Model.php"] = "<?php\nnamespace Illuminate\\Database\\Eloquent;\nabstract class Model {\n    protected $guarded = [];\n    public function save(): bool {}\n    public function touch(): bool {}\n}\n"
	files["vendor/laravel/framework/src/Database/Eloquent/SoftDeletes.php"] = "<?php\nnamespace Illuminate\\Database\\Eloquent;\n/** @method static static restoreOrCreate(array $attributes = []) */\ntrait SoftDeletes { public function restore(): bool {} }\n"
	files["app/Models/Base.php"] = "<?php\nnamespace App\\Models;\nabstract class Base extends \\Illuminate\\Database\\Eloquent\\Model { public function audit(): void {} }\n"
	files["app/Models/HasOwner.php"] = "<?php\nnamespace App\\Models;\ntrait HasOwner { public function scopeOwned($query): void {} }\n"
	files["app/Models/User.php"] = `<?php
namespace App\Models;
use Illuminate\Database\Eloquent\Relations\HasMany;
use Illuminate\Database\Eloquent\SoftDeletes;
class User extends Base {
    use HasOwner, SoftDeletes;
    protected $casts = ['settings' => 'array'];
    public function posts(): HasMany { return $this->hasMany(Post::class); }
    public function getInitialsAttribute(): string { return ''; }
    public function scopeActive($query): void {}
}
`
	return files
}

func memberNames(t *testing.T, out map[string]any) []string {
	t.Helper()
	members, ok := out["members"].([]any)
	if !ok {
		t.Fatalf("no members in %#v", out)
	}
	names := make([]string, 0, len(members))
	for _, raw := range members {
		names = append(names, raw.(map[string]any)["name"].(string))
	}
	return names
}

func TestModelSchemaLeavesInheritedMembersOutUnlessAsked(t *testing.T) {
	session, cleanup := newInProcessClient(t, newProjectSvc(t, modelSchemaProject()))
	defer cleanup()
	call := func(args map[string]any) map[string]any {
		res := callToolResult(t, session, "laravel_model_schema", args)
		if msg := toolErrorText(res); msg != "" {
			t.Fatal(msg)
		}
		return structuredMap(t, res.StructuredContent)
	}

	own := call(map[string]any{"fqn": `App\Models\User`})
	names := memberNames(t, own)
	// Columns, casts, accessors, relations and scopes, with those of the
	// app's own base class and traits.
	for _, name := range []string{"$id", "$email", "$settings", "$initials", "$posts", "posts", "scopeActive", "audit", "scopeOwned"} {
		if !slices.Contains(names, name) {
			t.Errorf("the model's own %s is missing from %v", name, names)
		}
	}
	framework := []string{"save", "touch", "$guarded", "restore", "restoreOrCreate"}
	for _, name := range framework {
		if slices.Contains(names, name) {
			t.Errorf("the framework's %s is left out by default, got %v", name, names)
		}
	}
	if own["memberCount"] != float64(len(names)) || own["inheritedMemberCount"] != float64(len(framework)) {
		t.Errorf("memberCount = %v, inheritedMemberCount = %v, want %d and %d", own["memberCount"], own["inheritedMemberCount"], len(names), len(framework))
	}
	if own["tableName"] != "users" || own["table"] == nil || own["relations"] == nil {
		t.Errorf("the table and relations stay, got %#v", own)
	}

	all := call(map[string]any{"fqn": `App\Models\User`, "includeInherited": true})
	allNames := memberNames(t, all)
	for _, name := range append(framework, names...) {
		if !slices.Contains(allNames, name) {
			t.Errorf("includeInherited lists %s, got %v", name, allNames)
		}
	}
	if all["memberCount"] != float64(len(allNames)) || len(allNames) != len(names)+len(framework) || all["inheritedMemberCount"] != float64(len(framework)) {
		t.Errorf("counts with inherited members = %v and %v for %d members", all["memberCount"], all["inheritedMemberCount"], len(allNames))
	}

	// A package's own model is described by what it declares itself.
	vendor := call(map[string]any{"fqn": `Illuminate\Database\Eloquent\Model`})
	if got := memberNames(t, vendor); !slices.Contains(got, "save") || !slices.Contains(got, "$guarded") {
		t.Errorf("a vendor class's own members are listed, got %v", got)
	}
}
