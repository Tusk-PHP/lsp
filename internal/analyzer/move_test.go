package analyzer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/composer"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestMoveToNamespaceUpdatesDeclaration(t *testing.T) {
	sources := map[string]string{
		"file:///app/Models/User.php": `<?php

namespace App\Models;

class User {
    public string $name;
}
`,
	}
	a, reader := setupRenameAnalyzer(sources)

	edit := a.MoveToNamespace(
		t.Context(),
		"file:///app/Models/User.php",
		sources["file:///app/Models/User.php"],
		"App\\Domain",
		nil,
		reader,
	)
	if edit == nil {
		t.Fatal("expected WorkspaceEdit for move namespace")
	}

	// Check namespace declaration was updated
	edits := edit.Changes["file:///app/Models/User.php"]
	found := false
	for _, e := range edits {
		if e.NewText == "App\\Domain" {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected namespace declaration updated to App\\Domain")
	}
}

func TestMoveToNamespaceUpdatesUseImports(t *testing.T) {
	sources := map[string]string{
		"file:///app/Models/User.php": `<?php

namespace App\Models;

class User {
    public string $name;
}
`,
		"file:///app/Http/Controllers/UserController.php": `<?php

namespace App\Http\Controllers;

use App\Models\User;

class UserController {
    public function show(User $user): User {
        return $user;
    }
}
`,
	}
	a, reader := setupRenameAnalyzer(sources)

	edit := a.MoveToNamespace(
		t.Context(),
		"file:///app/Models/User.php",
		sources["file:///app/Models/User.php"],
		"App\\Domain",
		nil,
		reader,
	)
	if edit == nil {
		t.Fatal("expected WorkspaceEdit")
	}

	// Check use import was updated in controller
	ctrlEdits := edit.Changes["file:///app/Http/Controllers/UserController.php"]
	found := false
	for _, e := range ctrlEdits {
		if strings.Contains(e.NewText, "App\\Domain\\User") {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected use import updated to App\\Domain\\User in controller")
		for _, e := range ctrlEdits {
			t.Logf("  edit: %q at %d:%d", e.NewText, e.Range.Start.Line, e.Range.Start.Character)
		}
	}
}

func TestMoveToNamespaceUpdatesFQNReferences(t *testing.T) {
	sources := map[string]string{
		"file:///app/Models/User.php": `<?php

namespace App\Models;

class User {}
`,
		"file:///app/Service.php": `<?php

namespace App;

class Service {
    public function create(): \App\Models\User {
        return new \App\Models\User();
    }
}
`,
	}
	a, reader := setupRenameAnalyzer(sources)

	edit := a.MoveToNamespace(
		t.Context(),
		"file:///app/Models/User.php",
		sources["file:///app/Models/User.php"],
		"App\\Domain",
		nil,
		reader,
	)
	if edit == nil {
		t.Fatal("expected WorkspaceEdit")
	}

	svcEdits := edit.Changes["file:///app/Service.php"]
	count := 0
	for _, e := range svcEdits {
		if strings.Contains(e.NewText, "\\App\\Domain\\User") {
			count++
		}
	}
	if count < 2 {
		t.Errorf("expected at least 2 FQN updates in Service.php, got %d", count)
	}
}

func TestMoveToNamespaceUpdatesPartialNamespaceReferences(t *testing.T) {
	sources := map[string]string{
		"file:///app/Http/Controllers/CategoryController.php": `<?php

namespace App\Http\Controllers;

class CategoryController {
    public function index(): void {}
}
`,
		"file:///routes/web.php": `<?php

use App\Http\Controllers;

Route::get('/categories', [Controllers\CategoryController::class, 'index']);
Route::get('/cats', [Controllers\CategoryController::class, 'show']);
`,
		"file:///routes/api.php": `<?php

use App\Http\Controllers\CategoryController;

Route::get('/api/categories', [CategoryController::class, 'index']);
`,
		"file:///app/Service.php": `<?php

namespace App;

use App\Http;

class Service {
    public function run(): void {
        $ctrl = new Http\Controllers\CategoryController();
    }
}
`,
	}
	a, reader := setupRenameAnalyzer(sources)

	edit := a.MoveToNamespace(
		t.Context(),
		"file:///app/Http/Controllers/CategoryController.php",
		sources["file:///app/Http/Controllers/CategoryController.php"],
		"App\\Http\\Controllers\\Api",
		nil,
		reader,
	)
	if edit == nil {
		t.Fatal("expected WorkspaceEdit")
	}

	// Check routes/web.php: Controllers\CategoryController → Controllers\Api\CategoryController
	webEdits := edit.Changes["file:///routes/web.php"]
	partialCount := 0
	for _, e := range webEdits {
		if e.NewText == "Controllers\\Api\\CategoryController" {
			partialCount++
		}
	}
	if partialCount < 2 {
		t.Errorf("expected at least 2 partial namespace updates in web.php, got %d", partialCount)
		for _, e := range webEdits {
			t.Logf("  edit: %q at line %d col %d-%d", e.NewText, e.Range.Start.Line, e.Range.Start.Character, e.Range.End.Character)
		}
	}

	// Check routes/api.php: direct import should be updated
	apiEdits := edit.Changes["file:///routes/api.php"]
	directFound := false
	for _, e := range apiEdits {
		if e.NewText == "App\\Http\\Controllers\\Api\\CategoryController" {
			directFound = true
			break
		}
	}
	if !directFound {
		t.Error("expected direct use import updated in api.php")
	}

	// Check app/Service.php: Http\Controllers\CategoryController → Http\Controllers\Api\CategoryController
	svcEdits := edit.Changes["file:///app/Service.php"]
	deepPartialFound := false
	for _, e := range svcEdits {
		if e.NewText == "Http\\Controllers\\Api\\CategoryController" {
			deepPartialFound = true
			break
		}
	}
	if !deepPartialFound {
		t.Error("expected deep partial namespace update in Service.php")
		for _, e := range svcEdits {
			t.Logf("  edit: %q at line %d col %d-%d", e.NewText, e.Range.Start.Line, e.Range.Start.Character, e.Range.End.Character)
		}
	}
}

func TestMoveToNamespaceIncludesFileRename(t *testing.T) {
	sources := map[string]string{
		"file:///project/app/Models/User.php": `<?php

namespace App\Models;

class User {}
`,
	}
	a, reader := setupRenameAnalyzer(sources)

	autoload := []composer.AutoloadEntry{
		{Namespace: "App", Path: "/project/app", IsVendor: false},
	}
	edit := a.MoveToNamespace(
		t.Context(),
		"file:///project/app/Models/User.php",
		sources["file:///project/app/Models/User.php"],
		"App\\Domain",
		autoload,
		reader,
	)
	if edit == nil {
		t.Fatal("expected WorkspaceEdit")
	}

	// Check DocumentChanges has a RenameFile operation
	foundRename := false
	for _, dc := range edit.DocumentChanges {
		if dc.RenameFile != nil {
			foundRename = true
			if !strings.Contains(dc.RenameFile.NewURI, "Domain") {
				t.Errorf("expected new URI to contain 'Domain', got %s", dc.RenameFile.NewURI)
			}
			if dc.RenameFile.Kind != "rename" {
				t.Errorf("expected kind 'rename', got %q", dc.RenameFile.Kind)
			}
			break
		}
	}
	if !foundRename {
		t.Error("expected RenameFile document change for PSR-4 file move")
	}
}

func TestMoveToNamespaceCodeAction(t *testing.T) {
	source := `<?php

namespace App\Models;

class User {}
`
	a, _ := setupRenameAnalyzer(map[string]string{"file:///test.php": source})

	// Cursor on class declaration line (line 4)
	actions := a.GetCodeActions("file:///test.php", source, protocol.CodeActionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: "file:///test.php"},
		Range: protocol.Range{
			Start: protocol.Position{Line: 4, Character: 0},
			End:   protocol.Position{Line: 4, Character: 0},
		},
		Context: protocol.CodeActionContext{},
	})

	foundMove := false
	for _, action := range actions {
		if action.Kind == "refactor.move" {
			foundMove = true
			break
		}
	}
	if !foundMove {
		t.Error("expected 'refactor.move' code action on class declaration line")
	}
}

func TestMoveToNamespaceCodeActionNotOnOtherLines(t *testing.T) {
	source := `<?php

namespace App\Models;

class User {
    public string $name;
}
`
	a, _ := setupRenameAnalyzer(map[string]string{"file:///test.php": source})

	// Cursor on property line (line 5) — should NOT offer move
	actions := a.GetCodeActions("file:///test.php", source, protocol.CodeActionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: "file:///test.php"},
		Range: protocol.Range{
			Start: protocol.Position{Line: 5, Character: 0},
			End:   protocol.Position{Line: 5, Character: 0},
		},
		Context: protocol.CodeActionContext{},
	})

	for _, action := range actions {
		if action.Kind == "refactor.move" {
			t.Error("should NOT offer 'refactor.move' on property line")
		}
	}
}

func TestMoveToNamespaceMovesTheFilesInterfaceEnumOrTrait(t *testing.T) {
	cases := []struct {
		name string
		decl string
	}{
		{"Payable", "interface Payable {}"},
		{"Status", "enum Status { case Paid; }"},
		{"Loggable", "trait Loggable {}"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			typeURI := "file:///app/Billing/" + c.name + ".php"
			useURI := "file:///app/Http/Checkout.php"
			sources := map[string]string{
				typeURI: "<?php\n\nnamespace App\\Billing;\n\n" + c.decl + "\n",
				useURI:  "<?php\n\nnamespace App\\Http;\n\nuse App\\Billing\\" + c.name + ";\n\nclass Checkout {}\n",
			}
			a, reader := setupRenameAnalyzer(sources)

			edit := a.MoveToNamespace(t.Context(), typeURI, sources[typeURI], `App\Payments`, nil, reader)
			if edit == nil {
				t.Fatal("expected a WorkspaceEdit")
			}
			own := edit.Changes[typeURI]
			if len(own) != 1 || own[0].NewText != `App\Payments` || own[0].Range.Start.Line != 2 {
				t.Errorf("namespace edit = %+v, want App\\Payments on line 2", own)
			}
			imports := edit.Changes[useURI]
			if len(imports) != 1 || imports[0].NewText != `App\Payments\`+c.name || imports[0].Range.Start.Line != 4 {
				t.Errorf("import edit = %+v, want App\\Payments\\%s on line 4", imports, c.name)
			}
		})
	}
}

func TestMoveToNamespaceNeedsANamespacedType(t *testing.T) {
	cases := map[string]string{
		"global class":   "<?php\nclass User {}\n",
		"functions only": "<?php\nnamespace App\\Helpers;\nfunction slugify() {}\n",
	}
	for name, source := range cases {
		t.Run(name, func(t *testing.T) {
			a, reader := setupRenameAnalyzer(map[string]string{"file:///app/file.php": source})
			if edit := a.MoveToNamespace(t.Context(), "file:///app/file.php", source, `App\Domain`, nil, reader); edit != nil {
				t.Errorf("expected no edit, got %+v", edit.Changes)
			}
		})
	}
}

func TestMoveToNamespaceLeavesLongerNamesAlone(t *testing.T) {
	sources := map[string]string{
		"file:///app/Http/Controllers/CategoryController.php": `<?php

namespace App\Http\Controllers;

class CategoryController {}
`,
		"file:///routes/web.php": `<?php

use App\Http\Controllers;

$a = [Controllers\CategoryController::class, \App\Http\Controllers\CategoryController::class];
$b = [MyControllers\CategoryController::class, Controllers\CategoryControllerTest::class];
$c = \App\Http\Controllers\CategoryControllers::class;
`,
	}
	a, reader := setupRenameAnalyzer(sources)

	edit := a.MoveToNamespace(
		t.Context(),
		"file:///app/Http/Controllers/CategoryController.php",
		sources["file:///app/Http/Controllers/CategoryController.php"],
		`App\Http\Controllers\Api`,
		nil,
		reader,
	)
	if edit == nil {
		t.Fatal("expected a WorkspaceEdit")
	}
	web := edit.Changes["file:///routes/web.php"]
	if len(web) != 2 {
		t.Fatalf("web.php edits = %+v, want only the two references on line 4", web)
	}
	for _, e := range web {
		if e.Range.Start.Line != 4 {
			t.Errorf("edit %+v touches a longer name on another line", e)
		}
	}
	if web[0].NewText != `Controllers\Api\CategoryController` || web[1].NewText != `\App\Http\Controllers\Api\CategoryController` {
		t.Errorf("web.php edits = %q, %q", web[0].NewText, web[1].NewText)
	}
}

func TestMoveToNamespaceReadsOtherFilesFromDiskWithoutAReader(t *testing.T) {
	dir := t.TempDir()
	userPath := filepath.Join(dir, "User.php")
	controllerPath := filepath.Join(dir, "UserController.php")
	userSource := "<?php\n\nnamespace App\\Models;\n\nclass User {}\n"
	controllerSource := "<?php\n\nnamespace App\\Http;\n\nuse App\\Models\\User;\n\nclass UserController {}\n"
	for path, src := range map[string]string{userPath: userSource, controllerPath: controllerSource} {
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	userURI, controllerURI := symbols.PathToURI(userPath), symbols.PathToURI(controllerPath)
	a, _ := setupRenameAnalyzer(map[string]string{userURI: userSource, controllerURI: controllerSource, "file:///gone/Missing.php": "<?php\nclass Missing {}\n"})

	edit := a.MoveToNamespace(t.Context(), userURI, userSource, `App\Domain`, nil, nil)
	if edit == nil {
		t.Fatal("expected a WorkspaceEdit")
	}
	imports := edit.Changes[controllerURI]
	if len(imports) != 1 || imports[0].NewText != `App\Domain\User` {
		t.Errorf("import edit read from disk = %+v, want App\\Domain\\User", imports)
	}
	if _, ok := edit.Changes["file:///gone/Missing.php"]; ok {
		t.Error("a file that can't be read should get no edits")
	}
}

func TestMoveToNamespaceCodeActionOnEachKindOfTypeDeclaration(t *testing.T) {
	for _, decl := range []string{"interface Payable {}", "enum Status { case Paid; }"} {
		t.Run(decl, func(t *testing.T) {
			source := "<?php\n\nnamespace App\\Billing;\n\n" + decl + "\n"
			a, _ := setupRenameAnalyzer(map[string]string{"file:///app/Billing/Type.php": source})
			actions := a.GetCodeActions("file:///app/Billing/Type.php", source, protocol.CodeActionParams{
				TextDocument: protocol.TextDocumentIdentifier{URI: "file:///app/Billing/Type.php"},
				Range:        protocol.Range{Start: protocol.Position{Line: 4}, End: protocol.Position{Line: 4}},
			})
			var move, copyNS bool
			for _, action := range actions {
				move = move || action.Kind == protocol.CodeActionRefactorMove
				copyNS = copyNS || strings.HasPrefix(action.Title, "Copy Namespace: App\\Billing")
			}
			if !move || !copyNS {
				t.Errorf("actions = %v, want move to namespace and copy namespace", actionTitles(actions))
			}
		})
	}
}

func TestMoveToNamespaceCodeActionOnATraitOnlyFile(t *testing.T) {
	source := "<?php\n\nnamespace App\\Billing;\n\ntrait Billable {}\n"
	uri := "file:///app/Billing/Billable.php"
	a, _ := setupRenameAnalyzer(map[string]string{uri: source})
	actions := a.GetCodeActions(uri, source, protocol.CodeActionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri},
		Range:        protocol.Range{Start: protocol.Position{Line: 4}, End: protocol.Position{Line: 4}},
	})
	var move, copyNS bool
	for _, action := range actions {
		move = move || action.Kind == protocol.CodeActionRefactorMove
		copyNS = copyNS || action.Title == "Copy Namespace: App\\Billing\\Billable"
	}
	if !move || !copyNS {
		t.Errorf("actions = %v, want move to namespace and copy namespace of the trait", actionTitles(actions))
	}
}

func TestGetFileNamespaceOfEachKindOfType(t *testing.T) {
	cases := map[string]string{
		"<?php\nnamespace App\\Billing;\nenum Status { case Paid; }\n": `App\Billing\Status`,
		"<?php\nenum Status { case Paid; }\n":                          "Status",
		"<?php\ninterface Payable {}\n":                                "Payable",
		"<?php\nnamespace App\\Billing;\ntrait Billable {}\n":          `App\Billing\Billable`,
		"<?php\ntrait Billable {}\n":                                   "Billable",
	}
	for source, want := range cases {
		a, _ := setupRenameAnalyzer(map[string]string{"file:///Status.php": source})
		if got := a.GetFileNamespace("file:///Status.php", source); got != want {
			t.Errorf("GetFileNamespace() = %q, want %q", got, want)
		}
	}
}
