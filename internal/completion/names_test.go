package completion

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func namesFixture() *symbols.Index {
	idx := symbols.NewIndex()
	idx.IndexFileWithSource("file:///app/Tools.php", `<?php
namespace App\Tools;
class Toolbox {}
interface Tooling {}
function toolify(string $s) {}
const TOOL_LIMIT = 3;
`, symbols.SourceProject)
	idx.IndexFileWithSource("file:///vendor/lib.php", `<?php
namespace Vendor\Lib;
function libhelper() {}
`, symbols.SourceVendor)
	idx.IndexFileWithSource("file:///app/global.php", "<?php\nfunction __libmagic() {}\nfunction libglobal() {}\n", symbols.SourceProject)
	idx.IndexFileWithSource("file:///app/Attr.php", "<?php\nnamespace App\\Attributes;\n#[\\Attribute]\nclass Audited {}\n", symbols.SourceProject)
	return idx
}

func TestUseStatementOffersSymbolsByName(t *testing.T) {
	p := NewProvider(namesFixture(), nil, "")
	items := itemsByLabel(itemsAtMarker(p, "file:///t.php", "<?php\nuse Tool|\n"))
	for fqn, kind := range map[string]protocol.CompletionItemKind{
		`App\Tools\Toolbox`: protocol.CompletionItemKindClass,
		`App\Tools\Tooling`: protocol.CompletionItemKindInterface,
	} {
		if got, ok := items[fqn]; !ok || got.Kind != kind {
			t.Errorf("use Tool: %s = %+v (present %v), want kind %v", fqn, got, ok, kind)
		}
	}
}

func TestNamespacePathMidSegmentOffersFunctionsAsCalls(t *testing.T) {
	p := NewProvider(namesFixture(), nil, "")
	items := itemsByLabel(itemsAtMarker(p, "file:///t.php", "<?php\n\\App\\Tools\\tool|\n"))
	fn, ok := items["toolify"]
	if !ok {
		t.Fatalf("\\App\\Tools\\tool offered %v", items)
	}
	if fn.Kind != protocol.CompletionItemKindFunction || fn.InsertText != "toolify($0)" || fn.InsertTextFormat != 2 || fn.Detail != `App\Tools\toolify` {
		t.Errorf("toolify = %+v", fn)
	}
	if _, ok := items["Toolbox"]; !ok {
		t.Errorf("Toolbox missing from %v", items)
	}
}

func TestGlobalCompletionSkipsLeakedAndMagicFunctions(t *testing.T) {
	p := NewProvider(namesFixture(), nil, "")
	items := itemsByLabel(itemsAtMarker(p, "file:///t.php", "<?php\nlib|\n"))
	if _, ok := items["libglobal"]; !ok {
		t.Errorf("global function libglobal missing from %v", items)
	}
	if _, ok := items["libhelper"]; ok {
		t.Error("a namespaced vendor function is offered as a global")
	}
	items = itemsByLabel(itemsAtMarker(p, "file:///t.php", "<?php\n__lib|\n"))
	if _, ok := items["__libmagic"]; ok {
		t.Error("a __ function is offered")
	}
}

func TestAttributeCompletion(t *testing.T) {
	idx := namesFixture()
	// An indexed file is read as PHP 8, where #[ starts an attribute rather
	// than a comment.
	const uri = "file:///app/Http/A.php"
	idx.IndexFile(uri, "<?php\n")

	symfony := itemsByLabel(itemsAtMarker(NewProvider(idx, nil, "symfony"), uri, "<?php\n#[|]\nclass A {}\n"))
	for _, label := range []string{"Override", "Route", "AsCommand", "AsMessageHandler"} {
		if _, ok := symfony[label]; !ok {
			t.Errorf("Symfony attribute %s missing from %v", label, symfony)
		}
	}
	plain := itemsByLabel(itemsAtMarker(NewProvider(idx, nil, ""), uri, "<?php\n#[|]\nclass A {}\n"))
	if _, ok := plain["Route"]; ok {
		t.Error("Route offered outside Symfony")
	}

	// An attribute class from another namespace is imported, inserted by its
	// short name.
	items := itemsByLabel(itemsAtMarker(NewProvider(idx, nil, ""), uri, "<?php\nnamespace App\\Http;\n#[Audi|]\nclass A {}\n"))
	audited, ok := items["Audited"]
	if !ok {
		t.Fatalf("Audited missing from %v", items)
	}
	if audited.Detail != `App\Attributes\Audited` || len(audited.AdditionalTextEdits) != 1 {
		t.Errorf("Audited = %+v, want an import edit", audited)
	}
}
