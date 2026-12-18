package mcpserver

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	frameworklaravel "github.com/Tusk-PHP/lsp/internal/framework/laravel"
	"github.com/Tusk-PHP/lsp/internal/models"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// newProjectSvc writes files (relative path → content) under a new temporary
// root and starts a service on it.
func newProjectSvc(t *testing.T, files map[string]string) *Service {
	t.Helper()
	root := t.TempDir()
	for rel, content := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	svc, err := New(context.Background(), Options{RootPath: root, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return svc
}

// migrationProject is a Laravel project whose schema comes from one migration.
func migrationProject() map[string]string {
	return map[string]string{
		".tusk-php.json":                       `{"framework":"laravel","databaseEnabled":true,"databaseSource":"migrations"}`,
		"composer.json":                        `{"autoload":{"psr-4":{"App\\\\":"app/"}}}`,
		"artisan":                              "#!/bin/sh\n",
		"app/Providers/AppServiceProvider.php": "<?php\nnamespace App\\Providers;\nclass AppServiceProvider {}\n",
		"app/Support/helpers.php":              "<?php\nnamespace App\\Support;\nfunction first_helper() {}\nfunction second_helper() {}\nconst LIMIT = 3;\n",
		"database/migrations/2024_01_01_000000_create_users_table.php": `<?php
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;
Schema::create('users', function (Blueprint $table) {
    $table->id();
    $table->string('email')->nullable();
});
Schema::create('teams', function (Blueprint $table) {
    $table->id();
    $table->string('name');
});
`,
	}
}

func callToolResult(t *testing.T, session *mcp.ClientSession, name string, args any) *mcp.CallToolResult {
	t.Helper()
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool(%s) error = %v", name, err)
	}
	return res
}

func toolErrorText(res *mcp.CallToolResult) string {
	if res == nil || !res.IsError {
		return ""
	}
	var b strings.Builder
	for _, c := range res.Content {
		if text, ok := c.(*mcp.TextContent); ok {
			b.WriteString(text.Text)
		}
	}
	return b.String()
}

func TestFindColumnAndDescribeTableTools(t *testing.T) {
	svc := newProjectSvc(t, migrationProject())
	session, cleanup := newInProcessClient(t, svc)
	defer cleanup()

	res := callToolResult(t, session, "db_find_column", map[string]any{"name": "id"})
	var found FindColumnOutput
	raw, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(raw, &found); err != nil {
		t.Fatal(err)
	}
	if found.Source != models.SchemaSourceMigrations || found.Connected || found.Caveat == "" {
		t.Fatalf("db_find_column provenance = %+v", found)
	}
	tables := map[string]bool{}
	for _, m := range found.Matches {
		tables[m.Table] = true
	}
	if !tables["users"] || !tables["teams"] {
		t.Fatalf("db_find_column(id) matches = %+v, want users and teams", found.Matches)
	}

	res = callToolResult(t, session, "db_find_column", map[string]any{"name": "missing_column"})
	if m := structuredMap(t, res.StructuredContent); m["matches"] != nil {
		t.Fatalf("db_find_column(missing_column) = %v, want no matches", m)
	}

	if msg := toolErrorText(callToolResult(t, session, "db_describe_table", map[string]any{"name": "nope"})); !strings.Contains(msg, `table "nope" not found`) {
		t.Fatalf("db_describe_table(nope) error = %q", msg)
	}

	doc := compactSchemaDocument(svc.Workspace.Schema)
	if doc.Tables["users"]["email"] == "" || !strings.HasSuffix(doc.Tables["users"]["email"], "?") {
		t.Fatalf("nullable email column = %q, want a type ending in ?", doc.Tables["users"]["email"])
	}
}

func TestSchemaHelpersWithoutSchema(t *testing.T) {
	if got := compactSchema(nil); len(got) != 0 {
		t.Fatalf("compactSchema(nil) = %v", got)
	}
	if got := compactSchemaTableNames(nil); got != nil {
		t.Fatalf("compactSchemaTableNames(nil) = %v", got)
	}
	if got := schemaSource(nil); got != models.SchemaSourceNone {
		t.Fatalf("schemaSource(nil) = %q", got)
	}
	if got := schemaSource(&models.Schema{}); got != models.SchemaSourceNone {
		t.Fatalf("schemaSource(empty) = %q", got)
	}
	doc := compactSchemaDocument(nil)
	if doc.Source != models.SchemaSourceNone || doc.Connected || len(doc.Tables) != 0 {
		t.Fatalf("compactSchemaDocument(nil) = %+v", doc)
	}

	svc := sharedSymfonySvc(t)
	if svc.runtime().Workspace.Schema == nil {
		if out := svc.findColumn("id"); out.Source != "" || len(out.Matches) != 0 {
			t.Fatalf("findColumn without schema = %+v", out)
		}
	}
}

func TestSymbolToolErrorsAndNamespaceMembers(t *testing.T) {
	svc := newProjectSvc(t, migrationProject())
	session, cleanup := newInProcessClient(t, svc)
	defer cleanup()

	if msg := toolErrorText(callToolResult(t, session, "php_explain_symbol", map[string]any{"fqn": `App\Missing`})); !strings.Contains(msg, "not found") {
		t.Fatalf("php_explain_symbol(missing) error = %q", msg)
	}
	if msg := toolErrorText(callToolResult(t, session, "php_find_references", map[string]any{"fqn": `App\Missing`})); !strings.Contains(msg, "not found") {
		t.Fatalf("php_find_references(missing) error = %q", msg)
	}
	if msg := toolErrorText(callToolResult(t, session, "laravel_route_to_controller", map[string]any{"name": "nope"})); !strings.Contains(msg, `route "nope" not found`) {
		t.Fatalf("laravel_route_to_controller(nope) error = %q", msg)
	}

	if msg := toolErrorText(callToolResult(t, session, "laravel_model_schema", map[string]any{"fqn": `App\Models\Missing`})); !strings.Contains(msg, `model "App\\Models\\Missing" not found`) {
		t.Fatalf("laravel_model_schema(missing) error = %q", msg)
	}

	res := callToolResult(t, session, "php_explain_symbol", map[string]any{"fqn": `App\Support\first_helper`})
	var explained SymbolExplanation
	raw, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(raw, &explained); err != nil {
		t.Fatal(err)
	}
	if explained.Symbol == nil || explained.Symbol.Kind != "function" {
		t.Fatalf("explained symbol = %+v", explained.Symbol)
	}
	names := map[string]bool{}
	for _, m := range explained.NamespaceMembers {
		names[m.FQN] = true
	}
	if !names[`App\Support\second_helper`] {
		t.Fatalf("namespace members = %+v, want App\\Support\\second_helper", explained.NamespaceMembers)
	}
}

func TestSymbolNamingHelpers(t *testing.T) {
	kinds := map[symbols.SymbolKind]string{
		symbols.KindClass:       "class",
		symbols.KindInterface:   "interface",
		symbols.KindTrait:       "trait",
		symbols.KindEnum:        "enum",
		symbols.KindFunction:    "function",
		symbols.KindMethod:      "method",
		symbols.KindProperty:    "property",
		symbols.KindConstant:    "constant",
		symbols.KindEnumCase:    "enum_case",
		symbols.SymbolKind(255): "unknown",
	}
	for kind, want := range kinds {
		if got := symbolKindName(kind); got != want {
			t.Errorf("symbolKindName(%d) = %q, want %q", kind, got, want)
		}
	}
	sources := map[symbols.SymbolSource]string{
		symbols.SourceProject:     "project",
		symbols.SourceBuiltin:     "builtin",
		symbols.SourceVendor:      "vendor",
		symbols.SymbolSource(255): "unknown",
	}
	for source, want := range sources {
		if got := symbolSourceName(source); got != want {
			t.Errorf("symbolSourceName(%d) = %q, want %q", source, got, want)
		}
	}

	if got := namespaceOf("strlen"); got != "" {
		t.Errorf("namespaceOf(strlen) = %q", got)
	}
	if got := namespaceOf(`App\Models\User`); got != `App\Models` {
		t.Errorf("namespaceOf(App\\Models\\User) = %q", got)
	}

	items := []*symbols.Symbol{{Name: "a", FQN: `N\a`}, {Name: "b", FQN: `N\b`}, {Name: "c", FQN: `N\c`}}
	if got := compactSymbols(items, 2); len(got) != 2 || got[1].FQN != `N\b` {
		t.Errorf("compactSymbols(limit 2) = %+v", got)
	}
	if got := compactSymbols(items, 0); len(got) != 3 {
		t.Errorf("compactSymbols(no limit) = %+v", got)
	}
}

func TestRouteHandlerLookups(t *testing.T) {
	svc := sharedLaravelSvc(t)
	if svc.routeHandlerSymbol(nil) != nil || svc.routeHandlerRange(nil) != nil {
		t.Fatal("a nil route has no handler")
	}
	missing := &frameworklaravel.RouteName{HandlerFQN: `App\Missing`, HandlerMethod: "index"}
	if svc.routeHandlerSymbol(missing) != nil || svc.routeHandlerRange(missing) != nil {
		t.Fatal("a route to a missing class has no handler")
	}

	// An invokable controller: the class itself is the handler when the
	// method isn't declared.
	cls := svc.runtime().Workspace.Index.SearchByPrefix("")
	var class *symbols.Symbol
	for _, sym := range cls {
		if sym.Kind == symbols.KindClass && sym.Source == symbols.SourceProject {
			class = sym
			break
		}
	}
	if class == nil {
		t.Fatal("no project class in the Laravel fixture")
	}
	route := &frameworklaravel.RouteName{HandlerFQN: class.FQN, HandlerMethod: "__noSuchMethod"}
	if got := svc.routeHandlerSymbol(route); got == nil || got.FQN != class.FQN {
		t.Fatalf("routeHandlerSymbol(class fallback) = %+v, want %s", got, class.FQN)
	}
	if got := svc.routeHandlerRange(route); got == nil || *got != class.Range {
		t.Fatalf("routeHandlerRange(class fallback) = %+v, want %+v", got, class.Range)
	}

	symfony := sharedSymfonySvc(t)
	if symfony.runtime().Workspace.RouteIndex == nil {
		if symfony.laravelRoutes() != nil || symfony.findLaravelRoute("home") != nil {
			t.Fatal("a project without Laravel routes lists none")
		}
	}
}

func TestDumpPaths(t *testing.T) {
	svc := newProjectSvc(t, migrationProject())

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := svc.Dump(ctx, t.TempDir()); err == nil {
		t.Fatal("Dump with a cancelled context should fail")
	}

	if err := svc.Dump(context.TODO(), "relative-out"); err != nil {
		t.Fatalf("Dump(relative) error = %v", err)
	}
	for _, name := range []string{"project-summary.md", "db-schema.compact.json", "symbols.json", "laravel-routes.json", "models.json"} {
		if _, err := os.Stat(filepath.Join(svc.RootPath, "relative-out", name)); err != nil {
			t.Errorf("Dump(relative) did not write %s: %v", name, err)
		}
	}

	if err := svc.Dump(context.TODO(), ""); err != nil {
		t.Fatalf("Dump(default) error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(svc.RootPath, ".tusk", "ai-context", "project-summary.md")); err != nil {
		t.Fatalf("Dump(default) did not write under .tusk/ai-context: %v", err)
	}
}

func TestDiagnosticsToolPaths(t *testing.T) {
	svc := newProjectSvc(t, migrationProject())
	session, cleanup := newInProcessClient(t, svc)
	defer cleanup()

	files := func(path string) []any {
		t.Helper()
		res := callToolResult(t, session, "php_diagnostics", map[string]any{"path": path})
		if res.IsError {
			t.Fatalf("php_diagnostics(%s) error = %s", path, toolErrorText(res))
		}
		got, _ := structuredMap(t, res.StructuredContent)["files"].([]any)
		return got
	}

	abs := filepath.Join(svc.RootPath, "app", "Support", "helpers.php")
	if got := files(abs); len(got) != 1 || got[0].(map[string]any)["path"] != "app/Support/helpers.php" {
		t.Fatalf("php_diagnostics(absolute path) files = %v", got)
	}
	if got := files("composer.json"); len(got) != 0 {
		t.Fatalf("php_diagnostics(composer.json) = %v, want no PHP files", got)
	}
	if got := files("app/Missing.php"); len(got) != 0 {
		t.Fatalf("php_diagnostics(missing file) = %v, want none", got)
	}
}
