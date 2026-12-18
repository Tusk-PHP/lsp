package analyzer

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/container"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func setupRenameAnalyzer(sources map[string]string) (*Analyzer, func(string) string) {
	idx := symbols.NewIndex()
	idx.RegisterBuiltins()
	for uri, src := range sources {
		idx.IndexFileWithSource(uri, src, symbols.SourceProject)
	}
	ca := container.NewContainerAnalyzer(idx, "/tmp", "none")
	a := NewAnalyzer(idx, ca)
	reader := func(uri string) string { return sources[uri] }
	return a, reader
}

func TestPrepareRenameVariable(t *testing.T) {
	source := `<?php
namespace App;
class Foo {
    public function bar() {
        $count = 0;
        $count++;
    }
}
`
	a, _ := setupRenameAnalyzer(map[string]string{"file:///test.php": source})

	// Cursor on $count
	result := a.PrepareRename("file:///test.php", source, protocol.Position{Line: 4, Character: 9})
	if result == nil {
		t.Fatal("expected PrepareRenameResult for $count")
	}
	if result.Placeholder != "$count" {
		t.Errorf("placeholder = %q, want $count", result.Placeholder)
	}
}

func TestPrepareRenameRejectsUnboundVariable(t *testing.T) {
	source := `<?php
function run() {
    echo $missing;
}
`
	a, _ := setupRenameAnalyzer(map[string]string{"file:///test.php": source})

	result := a.PrepareRename("file:///test.php", source, protocol.Position{Line: 2, Character: 10})
	if result != nil {
		t.Fatal("expected PrepareRename to reject unresolved variable")
	}
}

func TestPrepareRenameRejectsThis(t *testing.T) {
	source := `<?php
namespace App;
class Foo {
    public function bar() {
        $this->baz();
    }
}
`
	a, _ := setupRenameAnalyzer(map[string]string{"file:///test.php": source})

	result := a.PrepareRename("file:///test.php", source, protocol.Position{Line: 4, Character: 9})
	if result != nil {
		t.Error("should NOT allow renaming $this")
	}
}

func TestPrepareRenameRejectsBuiltin(t *testing.T) {
	source := `<?php
strlen("hello");
`
	a, _ := setupRenameAnalyzer(map[string]string{"file:///test.php": source})

	result := a.PrepareRename("file:///test.php", source, protocol.Position{Line: 1, Character: 2})
	if result != nil {
		t.Error("should NOT allow renaming built-in strlen")
	}
}

func TestPrepareRenameClass(t *testing.T) {
	source := `<?php
namespace App;
class UserService {
    public function find(): void {}
}
`
	a, _ := setupRenameAnalyzer(map[string]string{"file:///test.php": source})

	result := a.PrepareRename("file:///test.php", source, protocol.Position{Line: 2, Character: 8})
	if result == nil {
		t.Fatal("expected PrepareRenameResult for UserService")
	}
	if result.Placeholder != "UserService" {
		t.Errorf("placeholder = %q, want UserService", result.Placeholder)
	}
}

func TestRenameVariableLocalScope(t *testing.T) {
	source := `<?php
namespace App;
class Foo {
    public function bar() {
        $count = 0;
        echo $count;
        $count++;
    }
    public function other() {
        $count = 99;
    }
}
`
	a, reader := setupRenameAnalyzer(map[string]string{"file:///test.php": source})

	edit := a.Rename("file:///test.php", source, protocol.Position{Line: 4, Character: 9}, "$total", reader)
	if edit == nil {
		t.Fatal("expected WorkspaceEdit for variable rename")
	}
	edits := edit.Changes["file:///test.php"]
	// Should rename $count in bar() only (lines 4,5,6), not in other() (line 9)
	for _, e := range edits {
		if e.Range.Start.Line == 9 {
			t.Error("should NOT rename $count in other() method")
		}
		if e.NewText != "$total" {
			t.Errorf("NewText = %q, want $total", e.NewText)
		}
	}
	// Should have at least 3 edits (declaration + 2 usages in bar)
	if len(edits) < 3 {
		t.Errorf("expected at least 3 edits, got %d", len(edits))
	}
}

func TestRenameVariableForeachBinding(t *testing.T) {
	source := `<?php
function run(array $rows) {
    foreach ($rows as $key => $value) {
        echo $key;
        echo $value;
    }
}
`
	a, reader := setupRenameAnalyzer(map[string]string{"file:///test.php": source})

	edit := a.Rename("file:///test.php", source, protocol.Position{Line: 2, Character: 23}, "$index", reader)
	if edit == nil {
		t.Fatal("expected WorkspaceEdit for foreach key rename")
	}

	edits := edit.Changes["file:///test.php"]
	if len(edits) != 2 {
		t.Fatalf("expected 2 edits for foreach key rename, got %d", len(edits))
	}
	for _, e := range edits {
		if e.NewText != "$index" {
			t.Fatalf("rename text = %q, want $index", e.NewText)
		}
	}
}

func TestRenameClassAcrossFiles(t *testing.T) {
	sources := map[string]string{
		"file:///service.php": `<?php
namespace App;
class UserService {
    public function find(): void {}
}
`,
		"file:///controller.php": `<?php
namespace App;
use App\UserService;
class Controller {
    public function index(UserService $svc): void {
        $x = new UserService();
    }
}
`,
	}
	a, reader := setupRenameAnalyzer(sources)

	// Rename UserService on its declaration
	edit := a.Rename("file:///service.php", sources["file:///service.php"], protocol.Position{Line: 2, Character: 8}, "AccountService", reader)
	if edit == nil {
		t.Fatal("expected WorkspaceEdit for class rename")
	}

	// Should have edits in both files
	if len(edit.Changes) < 2 {
		t.Errorf("expected edits in at least 2 files, got %d", len(edit.Changes))
	}

	// Check controller file has renamed references
	ctrlEdits := edit.Changes["file:///controller.php"]
	found := false
	for _, e := range ctrlEdits {
		if e.NewText == "AccountService" {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected AccountService replacement in controller.php")
	}
}

func TestRenameMethodAcrossFiles(t *testing.T) {
	sources := map[string]string{
		"file:///service.php": `<?php
namespace App;
class Service {
    public function process(): void {}
}
`,
		"file:///caller.php": `<?php
namespace App;
use App\Service;
class Caller {
    public function run(Service $s): void {
        $s->process();
    }
}
`,
	}
	a, reader := setupRenameAnalyzer(sources)

	// Rename process method from its declaration
	edit := a.Rename("file:///service.php", sources["file:///service.php"], protocol.Position{Line: 3, Character: 23}, "execute", reader)
	if edit == nil {
		t.Fatal("expected WorkspaceEdit for method rename")
	}

	// Check caller file
	callerEdits := edit.Changes["file:///caller.php"]
	found := false
	for _, e := range callerEdits {
		if e.NewText == "execute" {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected 'execute' replacement in caller.php")
	}
}

func TestPrepareRenameRejectsVendor(t *testing.T) {
	idx := symbols.NewIndex()
	idx.RegisterBuiltins()
	idx.IndexFileWithSource("file:///vendor/logger.php", `<?php
namespace Monolog;
class Logger {
    public function info(string $msg): void {}
}
`, symbols.SourceVendor)
	ca := container.NewContainerAnalyzer(idx, "/tmp", "none")
	a := NewAnalyzer(idx, ca)

	source := `<?php
use Monolog\Logger;
$l = new Logger();
$l->info("hello");
`
	idx.IndexFileWithSource("file:///test.php", source, symbols.SourceProject)

	// Trying to rename Logger (vendor symbol) should be rejected
	result := a.PrepareRename("file:///test.php", source, protocol.Position{Line: 2, Character: 12})
	if result != nil {
		t.Error("should NOT allow renaming vendor class Logger")
	}
}

func TestRenamePropertyFromDeclaration(t *testing.T) {
	sources := map[string]string{
		"file:///model.php": `<?php
namespace App;
class User {
    public string $name;
    public function getName(): string {
        return $this->name;
    }
}
`,
		"file:///use.php": `<?php
namespace App;
use App\User;
class Test {
    public function run(User $u): void {
        echo $u->name;
    }
}
`,
	}
	a, reader := setupRenameAnalyzer(sources)

	// Rename $name property from its declaration (cursor on $name)
	edit := a.Rename("file:///model.php", sources["file:///model.php"],
		protocol.Position{Line: 3, Character: 20}, "fullName", reader)
	if edit == nil {
		t.Fatal("expected WorkspaceEdit for property rename from declaration")
	}

	// Check model.php has both $fullName (declaration) and ->fullName (this access)
	modelEdits := edit.Changes["file:///model.php"]
	declFound := false
	accessFound := false
	for _, e := range modelEdits {
		if strings.Contains(e.NewText, "$") {
			declFound = true
		}
		if e.NewText == "fullName" {
			accessFound = true
		}
	}
	if !declFound {
		t.Error("expected $fullName declaration edit in model.php")
	}
	if !accessFound {
		t.Error("expected ->fullName access edit in model.php")
	}

	// Check use.php has ->fullName
	useEdits := edit.Changes["file:///use.php"]
	found := false
	for _, e := range useEdits {
		if e.NewText == "fullName" {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected ->fullName access edit in use.php")
	}
}

func TestRenamePropertyFromAccess(t *testing.T) {
	sources := map[string]string{
		"file:///model.php": `<?php
namespace App;
class User {
    public string $email;
}
`,
		"file:///use.php": `<?php
namespace App;
use App\User;
class Test {
    public function run(User $u): void {
        echo $u->email;
    }
}
`,
	}
	a, reader := setupRenameAnalyzer(sources)

	// Rename from ->email access site
	edit := a.Rename("file:///use.php", sources["file:///use.php"],
		protocol.Position{Line: 5, Character: 18}, "address", reader)
	if edit == nil {
		t.Fatal("expected WorkspaceEdit for property rename from access site")
	}

	// Should update declaration in model.php
	modelEdits := edit.Changes["file:///model.php"]
	found := false
	for _, e := range modelEdits {
		if strings.Contains(e.NewText, "address") {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected address replacement in model.php declaration")
	}
}

func TestRenameInterfaceAcrossFiles(t *testing.T) {
	sources := map[string]string{
		"file:///iface.php": `<?php
namespace App\Contracts;
interface Cacheable {
    public function getCacheKey(): string;
}
`,
		"file:///impl.php": `<?php
namespace App\Models;
use App\Contracts\Cacheable;
class Product implements Cacheable {
    public function getCacheKey(): string { return 'product'; }
}
`,
	}
	a, reader := setupRenameAnalyzer(sources)

	edit := a.Rename("file:///iface.php", sources["file:///iface.php"],
		protocol.Position{Line: 2, Character: 12}, "Storable", reader)
	if edit == nil {
		t.Fatal("expected WorkspaceEdit for interface rename")
	}

	// Check impl.php has the rename in use and implements
	implEdits := edit.Changes["file:///impl.php"]
	count := 0
	for _, e := range implEdits {
		if e.NewText == "Storable" {
			count++
		}
	}
	if count < 2 {
		t.Errorf("expected at least 2 replacements in impl.php (use + implements), got %d", count)
	}
}

func TestRenameVariableWithDollarPrefix(t *testing.T) {
	source := `<?php
function test() {
    $items = [];
    foreach ($items as $item) {
        echo $item;
    }
    return $items;
}
`
	a, reader := setupRenameAnalyzer(map[string]string{"file:///test.php": source})

	// Rename $items — user provides "entries" without $
	edit := a.Rename("file:///test.php", source, protocol.Position{Line: 2, Character: 5}, "entries", reader)
	if edit == nil {
		t.Fatal("expected WorkspaceEdit for variable rename")
	}

	edits := edit.Changes["file:///test.php"]
	for _, e := range edits {
		if !strings.HasPrefix(e.NewText, "$") {
			t.Errorf("expected $ prefix in variable rename, got %q", e.NewText)
		}
	}
	// Should have 3 occurrences of $items (lines 2, 3, 6)
	if len(edits) < 3 {
		t.Errorf("expected at least 3 edits for $items, got %d", len(edits))
	}
}

func TestRenameEnumAcrossFiles(t *testing.T) {
	sources := map[string]string{
		"file:///status.php": `<?php
namespace App\Enums;
enum Status: string {
    case Active = 'active';
    case Inactive = 'inactive';
}
`,
		"file:///use.php": `<?php
namespace App;
use App\Enums\Status;
class Order {
    public Status $status;
}
`,
	}
	a, reader := setupRenameAnalyzer(sources)

	edit := a.Rename("file:///status.php", sources["file:///status.php"],
		protocol.Position{Line: 2, Character: 6}, "OrderStatus", reader)
	if edit == nil {
		t.Fatal("expected WorkspaceEdit for enum rename")
	}

	useEdits := edit.Changes["file:///use.php"]
	found := false
	for _, e := range useEdits {
		if e.NewText == "OrderStatus" {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected OrderStatus replacement in use.php")
	}
}

func TestGetCodeActionsCopyNamespace(t *testing.T) {
	source := `<?php
namespace App\Models;
class User {}
`
	a, _ := setupRenameAnalyzer(map[string]string{"file:///test.php": source})

	actions := a.GetCodeActions("file:///test.php", source, protocol.CodeActionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: "file:///test.php"},
		Range:        protocol.Range{},
		Context:      protocol.CodeActionContext{},
	})

	if len(actions) == 0 {
		t.Fatal("expected at least one code action")
	}
	found := false
	for _, action := range actions {
		if strings.Contains(action.Title, "App\\Models\\User") {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected code action with FQN App\\Models\\User")
	}
}

func TestGetFileNamespace(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{
			"class with namespace",
			"<?php\nnamespace App\\Models;\nclass User {}",
			"App\\Models\\User",
		},
		{
			"interface with namespace",
			"<?php\nnamespace App\\Contracts;\ninterface Payable {}",
			"App\\Contracts\\Payable",
		},
		{
			"namespace only",
			"<?php\nnamespace App\\Helpers;\nfunction foo() {}",
			"App\\Helpers",
		},
		{
			"no namespace",
			"<?php\nclass GlobalClass {}",
			"GlobalClass",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, _ := setupRenameAnalyzer(map[string]string{"file:///test.php": tt.source})
			got := a.GetFileNamespace("file:///test.php", tt.source)
			if got != tt.want {
				t.Errorf("GetFileNamespace() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPrepareRenamePropertyAccessOffersTheBareName(t *testing.T) {
	source := `<?php
namespace App;
class Counter {
    public int $total = 0;
    public function bump(): void {
        $this->total++;
    }
}
`
	a, _ := setupRenameAnalyzer(map[string]string{"file:///Counter.php": source})

	result := a.PrepareRename("file:///Counter.php", source, positionOf(t, source, "total++"))
	if result == nil {
		t.Fatal("expected ->total to be renamable")
	}
	if result.Placeholder != "total" {
		t.Errorf("placeholder = %q, want total (no $ on an access)", result.Placeholder)
	}
}

func TestPrepareRenameAcceptsDeclarationsOfAFileNotInTheIndex(t *testing.T) {
	source := `<?php
class Ghost {
    public function haunt() {}
}
interface Spirit {}
enum Mood { case Calm; }
function spook() {}
`
	a, _ := setupRenameAnalyzer(nil)

	for _, name := range []string{"Ghost", "haunt", "Spirit", "Mood", "spook"} {
		t.Run(name, func(t *testing.T) {
			pos := positionOf(t, source, name)
			result := a.PrepareRename("file:///unindexed.php", source, pos)
			if result == nil {
				t.Fatalf("expected %s, declared in the file, to be renamable", name)
			}
			if result.Placeholder != name {
				t.Errorf("placeholder = %q, want %q", result.Placeholder, name)
			}
			if result.Range.Start != pos || result.Range.End.Character != pos.Character+len(name) {
				t.Errorf("range = %+v, want the word %s at %+v", result.Range, name, pos)
			}
		})
	}
}

func TestPrepareRenameRejectsUnknownNamesAndUnresolvedMembers(t *testing.T) {
	source := `<?php
function run($thing) {
    Unknown::create();
    $thing->missing();
    undefined_function();
}
`
	a, _ := setupRenameAnalyzer(map[string]string{"file:///run.php": source})

	for _, needle := range []string{"Unknown", "missing", "undefined_function"} {
		if got := a.PrepareRename("file:///run.php", source, positionOf(t, source, needle)); got != nil {
			t.Errorf("%s: expected no rename, got %+v", needle, got)
		}
	}
	if got := a.PrepareRename("file:///run.php", source, protocol.Position{Line: 40, Character: 0}); got != nil {
		t.Errorf("past the end of the file: expected no rename, got %+v", got)
	}
}

func TestRenameReturnsNothingWithoutASymbol(t *testing.T) {
	source := `<?php
function run() {
    echo $missing;
    undefined_function();
}
`
	a, reader := setupRenameAnalyzer(map[string]string{"file:///run.php": source})

	cases := map[string]protocol.Position{
		"past the end of the file": {Line: 40, Character: 0},
		"whitespace":               {Line: 1, Character: 16},
		"unbound variable":         positionOf(t, source, "$missing"),
		"unknown function":         positionOf(t, source, "undefined_function"),
	}
	for name, pos := range cases {
		if edit := a.Rename("file:///run.php", source, pos, "renamed", reader); edit != nil {
			t.Errorf("%s: expected no edit, got %+v", name, edit.Changes)
		}
	}
}

func TestFindWordEditsReplacesWholeIdentifiersOnly(t *testing.T) {
	line := `$user = new User(); $users = UserRepo::find(User::class); $User; User`
	edits := findWordEdits(line, 3, "User", "Member")

	var cols []int
	for _, e := range edits {
		if e.NewText != "Member" || e.Range.Start.Line != 3 || e.Range.End.Line != 3 {
			t.Fatalf("unexpected edit %+v", e)
		}
		if got := line[e.Range.Start.Character:e.Range.End.Character]; got != "User" {
			t.Fatalf("edit covers %q, want User", got)
		}
		cols = append(cols, e.Range.Start.Character)
	}
	want := []int{
		strings.Index(line, "User("),
		strings.Index(line, "User::class"),
		strings.LastIndex(line, "User"),
	}
	if len(cols) != len(want) {
		t.Fatalf("edit columns = %v, want %v", cols, want)
	}
	for i := range want {
		if cols[i] != want[i] {
			t.Fatalf("edit columns = %v, want %v", cols, want)
		}
	}

	if edits := findWordEdits("no match here", 0, "User", "Member"); edits != nil {
		t.Errorf("expected no edits, got %+v", edits)
	}
}

func TestGetWordRangeAtReturnsTheWordUnderTheCursor(t *testing.T) {
	source := "<?php\n$total = compute_total();\n"
	word, rng := getWordRangeAt(source, protocol.Position{Line: 1, Character: 12})
	if word != "compute_total" {
		t.Fatalf("word = %q, want compute_total", word)
	}
	if rng.Start.Character != 9 || rng.End.Character != 22 || rng.Start.Line != 1 {
		t.Errorf("range = %+v, want line 1 columns 9-22", rng)
	}
}
