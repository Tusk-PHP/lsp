package analyzer

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/container"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestTypeDefinitionVariable(t *testing.T) {
	a, src := setupAnalyzer(t)

	pos := charPosOf(t, src, "$handler", "$handler->getLogger")
	locs := a.FindTypeDefinition("file:///project/src/Service.php", src, pos)
	if len(locs) != 1 {
		t.Fatalf("expected 1 type definition, got %d", len(locs))
	}
	if !strings.Contains(locs[0].URI, "StreamHandler.php") {
		t.Fatalf("expected StreamHandler type definition, got %s", locs[0].URI)
	}
}

func TestTypeDefinitionMethodReturn(t *testing.T) {
	a, src := setupAnalyzer(t)

	pos := charPosOf(t, src, "getLogger", "getLogger()->info")
	locs := a.FindTypeDefinition("file:///project/src/Service.php", src, pos)
	if len(locs) != 1 {
		t.Fatalf("expected 1 type definition, got %d", len(locs))
	}
	if !strings.Contains(locs[0].URI, "Logger.php") {
		t.Fatalf("expected Logger type definition, got %s", locs[0].URI)
	}
}

func TestImplementationInterfaceAndMethod(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///contracts.php", `<?php
namespace App\Contracts;
interface CacheStore {
    public function get(string $key): string;
}
`)
	idx.IndexFile("file:///stores.php", `<?php
namespace App\Stores;
use App\Contracts\CacheStore;

abstract class BaseStore implements CacheStore {}

class RedisStore extends BaseStore {
    public function get(string $key): string { return $key; }
}

class FileStore implements CacheStore {
    public function get(string $key): string { return $key; }
}
`)

	a := NewAnalyzer(idx, container.NewContainerAnalyzer(idx, "/tmp", "none"))
	source := `<?php
namespace App\Contracts;
interface CacheStore {
    public function get(string $key): string;
}
`

	typePos := protocol.Position{Line: 2, Character: strings.Index(strings.Split(source, "\n")[2], "CacheStore")}
	typeLocs := a.FindImplementation("file:///contracts.php", source, typePos)
	if len(typeLocs) != 2 {
		t.Fatalf("expected 2 concrete implementors, got %d", len(typeLocs))
	}

	methodPos := protocol.Position{Line: 3, Character: strings.Index(strings.Split(source, "\n")[3], "get")}
	methodLocs := a.FindImplementation("file:///contracts.php", source, methodPos)
	if len(methodLocs) != 2 {
		t.Fatalf("expected 2 concrete method implementations, got %d", len(methodLocs))
	}
}

func TestImplementationAbstractClass(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///handlers.php", `<?php
namespace App;

abstract class BaseHandler {
    abstract public function handle(): string;
}

class HttpHandler extends BaseHandler {
    public function handle(): string { return 'http'; }
}

abstract class MidHandler extends BaseHandler {}

class QueueHandler extends MidHandler {
    public function handle(): string { return 'queue'; }
}
`)

	a := NewAnalyzer(idx, container.NewContainerAnalyzer(idx, "/tmp", "none"))
	source := idx.GetFileSource("file:///handlers.php")

	typePos := protocol.Position{Line: 3, Character: strings.Index(strings.Split(source, "\n")[3], "BaseHandler")}
	typeLocs := a.FindImplementation("file:///handlers.php", source, typePos)
	if len(typeLocs) != 2 {
		t.Fatalf("expected 2 concrete descendants, got %d", len(typeLocs))
	}

	methodPos := protocol.Position{Line: 4, Character: strings.Index(strings.Split(source, "\n")[4], "handle")}
	methodLocs := a.FindImplementation("file:///handlers.php", source, methodPos)
	if len(methodLocs) != 2 {
		t.Fatalf("expected 2 concrete method implementations, got %d", len(methodLocs))
	}
}

func TestDefinitionOnBuiltinReturnsNone(t *testing.T) {
	idx := symbols.NewIndex()
	idx.RegisterBuiltins()

	source := "<?php\n$x = array_reverse([]);\n"
	idx.IndexFileWithSource("file:///project/test.php", source, symbols.SourceProject)

	a := NewAnalyzer(idx, container.NewContainerAnalyzer(idx, "/tmp", "none"))

	// Position the cursor on "array_reverse"
	lines := strings.Split(source, "\n")
	col := strings.Index(lines[1], "array_reverse")
	if col < 0 {
		t.Fatalf("could not find array_reverse in source")
	}
	pos := protocol.Position{Line: 1, Character: col}

	loc := a.FindDefinition("file:///project/test.php", source, pos)
	if loc != nil {
		t.Fatalf("expected nil location for builtin array_reverse, got %+v", loc)
	}
}

func TestImplementationInterfaceImplementedOnlyByEnums(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///contracts.php", `<?php
namespace App\Contracts;
interface StatusLabel {
    public function label(): string;
}
`)
	idx.IndexFile("file:///status.php", `<?php
namespace App\Domain;
use App\Contracts\StatusLabel;

enum Status: string implements StatusLabel {
    case Draft = 'draft';

    public function label(): string {
        return 'Draft';
    }
}
`)

	a := NewAnalyzer(idx, container.NewContainerAnalyzer(idx, "/tmp", "none"))
	source := idx.GetFileSource("file:///contracts.php")

	typePos := protocol.Position{Line: 2, Character: strings.Index(strings.Split(source, "\n")[2], "StatusLabel")}
	typeLocs := a.FindImplementation("file:///contracts.php", source, typePos)
	if len(typeLocs) != 1 {
		t.Fatalf("expected 1 enum implementor, got %d", len(typeLocs))
	}
	if got := typeLocs[0].URI; got != "file:///status.php" {
		t.Fatalf("expected enum implementor in status.php, got %s", got)
	}
}

func TestTypeDefinitionOfAMethodNamedInItsDeclaration(t *testing.T) {
	source := `<?php
namespace App;

class Shop {
    public function checkout(): Receipt {
        return new Receipt();
    }
}
`
	a, _ := setupRenameAnalyzer(map[string]string{
		"file:///shop.php":    source,
		"file:///receipt.php": "<?php\nnamespace App;\nclass Receipt {}\n",
	})

	locs := a.FindTypeDefinition("file:///shop.php", source, charPosOf(t, source, "checkout", "function checkout"))
	if len(locs) != 1 || locs[0].URI != "file:///receipt.php" {
		t.Errorf("type definition of checkout = %+v, want its return type Receipt", locs)
	}
}

func TestDefinitionThroughAContainerMakeWithAClassConstant(t *testing.T) {
	source := `<?php
namespace App;

use App\Services\Mailer;

class Notifier {
    public function notify($app) {
        $app->make(Mailer::class)->send();
    }
}
`
	a, _ := setupRenameAnalyzer(map[string]string{
		"file:///notifier.php": source,
		"file:///mailer.php":   "<?php\nnamespace App\\Services;\nclass Mailer {\n    public function send(): void {}\n}\n",
	})

	loc := a.FindDefinition("file:///notifier.php", source, charPosOf(t, source, "send", "->send()"))
	if loc == nil || loc.URI != "file:///mailer.php" {
		t.Fatalf("send() on what the container makes goes to Mailer::send, got %+v", loc)
	}
}

func TestImplementationSkipsAbstractAndConcreteMembers(t *testing.T) {
	source := `<?php
namespace App;
interface Shape { public function area(): float; }
abstract class Polygon implements Shape { abstract public function area(): float; }
class Square extends Polygon { public function area(): float { return 1.0; } }
class Circle implements Shape { public function area(): float { return 2.0; } }
`
	uri := "file:///shapes.php"
	a, _ := setupRenameAnalyzer(map[string]string{uri: source})

	locs := a.FindImplementation(uri, source, positionOf(t, source, "area(): float; }\nabstract"))
	lines := map[int]bool{}
	for _, l := range locs {
		lines[l.Range.Start.Line] = true
	}
	if len(locs) != 2 || !lines[4] || !lines[5] {
		t.Errorf("Shape::area implementations = %+v, want Square's and Circle's, not the abstract Polygon's", locs)
	}

	if got := a.FindImplementation(uri, source, positionOf(t, source, "area(): float { return 2.0")); got != nil {
		t.Errorf("a concrete class's method has no implementations, got %+v", got)
	}
	if got := a.FindImplementation(uri, source, protocol.Position{Line: 0, Character: 5}); got != nil {
		t.Errorf("nothing under the cursor, got %+v", got)
	}
	unknown := "<?php\nUnknownThing::run();\n"
	if got := a.FindImplementation("file:///unknown.php", unknown, positionOf(t, unknown, "UnknownThing")); got != nil {
		t.Errorf("an unknown class has no implementations, got %+v", got)
	}
}

func TestTypeDefinitionOfNamesAndMembers(t *testing.T) {
	source := `<?php
namespace App;
enum Status { case Paid; }
class Invoice {
    const PREFIX = 'INV';
    public function status(): Status { return Status::Paid; }
}
function run(Invoice $invoice, $unknown) {
    $invoice->status();
    $unknown->status();
    echo Invoice::PREFIX;
}
`
	uri := "file:///invoice.php"
	a, _ := setupRenameAnalyzer(map[string]string{uri: source})

	for needle, line := range map[string]int{"Status::Paid": 2, "Invoice $invoice": 3} {
		locs := a.FindTypeDefinition(uri, source, positionOf(t, source, needle))
		if len(locs) != 1 || locs[0].URI != uri || locs[0].Range.Start.Line != line {
			t.Errorf("%s: type definition = %+v, want line %d", needle, locs, line)
		}
	}
	if locs := a.FindTypeDefinition(uri, source, positionOf(t, source, "status();\n    $unknown")); len(locs) != 1 || locs[0].Range.Start.Line != 2 {
		t.Errorf("$invoice->status(): type definition = %+v, want the Status enum", locs)
	}
	// An unresolved receiver and a class constant have no type to go to.
	for _, needle := range []string{"status();\n    echo", "PREFIX;"} {
		if locs := a.FindTypeDefinition(uri, source, positionOf(t, source, needle)); locs != nil {
			t.Errorf("%q: expected no type definition, got %+v", needle, locs)
		}
	}
}
