package analyzer

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestGetDocumentSymbolsListsEveryKindOfDeclaration(t *testing.T) {
	source := `<?php
namespace App;

class Invoice {
    public float $amount;
    public function total(): float { return $this->amount; }
}

interface Payable {
    public function pay(): void;
}

enum Status: string {
    case Paid = 'paid';
}

function format_money(float $amount): string { return ''; }
`
	a, _ := setupRenameAnalyzer(map[string]string{"file:///app/Invoice.php": source})

	syms := a.GetDocumentSymbols("file:///app/Invoice.php", source)
	want := []struct {
		name string
		kind protocol.SymbolKind
		line int
	}{
		{"Invoice", protocol.SymbolKindClass, 3},
		{"Payable", protocol.SymbolKindInterface, 8},
		{"Status", protocol.SymbolKindEnum, 12},
		{"format_money", protocol.SymbolKindFunction, 16},
	}
	if len(syms) != len(want) {
		t.Fatalf("got %d symbols %+v, want %d", len(syms), syms, len(want))
	}
	for i, w := range want {
		got := syms[i]
		if got.Name != w.name || got.Kind != w.kind || got.Range.Start.Line != w.line || got.SelectionRange.Start.Line != w.line {
			t.Errorf("symbol %d = %s kind %d line %d, want %s kind %d line %d", i, got.Name, got.Kind, got.Range.Start.Line, w.name, w.kind, w.line)
		}
	}

	children := syms[0].Children
	if len(children) != 2 {
		t.Fatalf("Invoice children = %+v, want the method and the property", children)
	}
	if children[0].Name != "total" || children[0].Kind != protocol.SymbolKindMethod || children[0].Detail != "public" {
		t.Errorf("first child = %+v, want public method total", children[0])
	}
	if children[1].Name != "$amount" || children[1].Kind != protocol.SymbolKindProperty || children[1].Detail != "float" {
		t.Errorf("second child = %+v, want float property $amount", children[1])
	}
}

func TestProtocolSymbolKindMapsEveryIndexKind(t *testing.T) {
	cases := map[symbols.SymbolKind]protocol.SymbolKind{
		symbols.KindClass:       protocol.SymbolKindClass,
		symbols.KindInterface:   protocol.SymbolKindInterface,
		symbols.KindTrait:       protocol.SymbolKindClass,
		symbols.KindEnum:        protocol.SymbolKindEnum,
		symbols.KindFunction:    protocol.SymbolKindFunction,
		symbols.KindMethod:      protocol.SymbolKindMethod,
		symbols.KindProperty:    protocol.SymbolKindProperty,
		symbols.KindConstant:    protocol.SymbolKindConstant,
		symbols.KindEnumCase:    protocol.SymbolKindEnumMember,
		symbols.SymbolKind(255): protocol.SymbolKindObject,
	}
	for kind, want := range cases {
		if got := protocolSymbolKind(kind); got != want {
			t.Errorf("protocolSymbolKind(%v) = %d, want %d", kind, got, want)
		}
	}
}

func TestSymbolContainerName(t *testing.T) {
	cases := []struct {
		sym  symbols.Symbol
		want string
	}{
		{symbols.Symbol{Kind: symbols.KindMethod, FQN: `App\Invoice::total`, ParentFQN: `App\Invoice`}, `App\Invoice`},
		{symbols.Symbol{Kind: symbols.KindEnumCase, FQN: `App\Status::Paid`, ParentFQN: `App\Status`}, `App\Status`},
		{symbols.Symbol{Kind: symbols.KindClass, FQN: `App\Billing\Invoice`}, `App\Billing`},
		{symbols.Symbol{Kind: symbols.KindFunction, FQN: `format_money`}, ""},
	}
	for _, c := range cases {
		if got := symbolContainerName(&c.sym); got != c.want {
			t.Errorf("symbolContainerName(%s) = %q, want %q", c.sym.FQN, got, c.want)
		}
	}
}

func TestGetWorkspaceSymbolsWithAnEmptyQueryListsTypesFirst(t *testing.T) {
	sources := map[string]string{
		"file:///app/helpers.php": `<?php
namespace App;
function alpha_helper() {}
`,
		"file:///app/Zebra.php": `<?php
namespace App;
interface Zebra {}
`,
		"file:///app/Yak.php": `<?php
namespace App;
trait Yak {}
`,
	}
	a, _ := setupRenameAnalyzer(sources)

	results := a.GetWorkspaceSymbols("   ")
	index := map[string]int{}
	for i, r := range results {
		index[r.Name] = i
	}
	for _, name := range []string{"Yak", "Zebra", "alpha_helper"} {
		if _, ok := index[name]; !ok {
			t.Fatalf("expected %s among %+v", name, results)
		}
	}
	if index["Yak"] > index["Zebra"] || index["Zebra"] > index["alpha_helper"] {
		t.Errorf("order = %v, want types by name and then functions", index)
	}
	got := results[index["Yak"]]
	if got.Kind != protocol.SymbolKindClass || got.ContainerName != "App" || got.Location.URI != "file:///app/Yak.php" {
		t.Errorf("Yak = %+v, want a class-kind symbol in App from Yak.php", got)
	}
	if fn := results[index["alpha_helper"]]; fn.Kind != protocol.SymbolKindFunction {
		t.Errorf("alpha_helper kind = %d, want function", fn.Kind)
	}
}
