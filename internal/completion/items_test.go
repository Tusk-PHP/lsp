package completion

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/types"
)

const itemsFixture = `<?php
namespace App;
class Mailer {
    /** Sends the message now. */
    public function send(string $to, string ...$cc): bool {}

    /**
     * Queues the message.
     * @return list<string>
     */
    public function queue() {}

    public function untyped() {}

    /** @var array<int, string> */
    public $recipients;

    public $anything;

    public int $retries;

    const LIMIT = 10;
}
`

func TestLazyMemberItemsResolveLater(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///app/Mailer.php", itemsFixture)
	src := "<?php\nfunction f(\\App\\Mailer $m) {\n    $m->|\n}\n"

	eager := itemsByLabel(itemsAtMarker(NewProvider(idx, nil, ""), "file:///t.php", src))
	send := eager["send"]
	if send.Detail != `App\Mailer::send(string $to, string ...$cc): bool` || send.Documentation != "Sends the message now." || send.Data != nil {
		t.Fatalf("eager send item = %+v", send)
	}

	lazy := NewProvider(idx, nil, "")
	lazy.SetLazyResolve(true, true)
	items := itemsByLabel(itemsAtMarker(lazy, "file:///t.php", src))
	item := items["send"]
	if item.Detail != "" || item.Documentation != "" || item.Data == nil || item.Data.Symbol != `App\Mailer::send` {
		t.Fatalf("lazy send item = %+v, want no detail or documentation and the symbol to resolve", item)
	}
	resolved := lazy.ResolveCompletionItem(item)
	if resolved.Detail != send.Detail || resolved.Documentation != send.Documentation {
		t.Errorf("resolved = %q / %q, want %q / %q", resolved.Detail, resolved.Documentation, send.Detail, send.Documentation)
	}

	// Only the documentation is left for later: the detail comes at once and
	// resolving keeps it.
	docOnly := NewProvider(idx, nil, "")
	docOnly.SetLazyResolve(true, false)
	item = itemsByLabel(itemsAtMarker(docOnly, "file:///t.php", src))["send"]
	if item.Detail != send.Detail || item.Documentation != "" || item.Data == nil {
		t.Fatalf("documentation-only lazy item = %+v", item)
	}
	item.Detail = "kept"
	if got := docOnly.ResolveCompletionItem(item); got.Detail != "kept" || got.Documentation != send.Documentation {
		t.Errorf("resolve overwrote the detail or missed the documentation: %+v", got)
	}
}

func TestResolveCompletionItemWithoutASymbol(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///app/Mailer.php", itemsFixture)
	p := NewProvider(idx, nil, "")
	for _, item := range []protocol.CompletionItem{
		{Label: "plain"},
		{Label: "empty", Data: &protocol.CompletionItemData{}},
		{Label: "gone", Data: &protocol.CompletionItemData{Symbol: `App\Missing::run`}},
	} {
		if got := p.ResolveCompletionItem(item); got.Detail != "" || got.Documentation != "" {
			t.Errorf("%s resolved to %+v, want it unchanged", item.Label, got)
		}
	}
}

func TestFormatDetail(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///app/Mailer.php", itemsFixture)
	idx.IndexFile("file:///app/helpers.php", "<?php\nnamespace App;\nfunction helper(int $n) {}\nenum Suit { case Hearts; }\n")
	for fqn, want := range map[string]string{
		`App\Mailer::queue`:       `App\Mailer::queue(): list<string>`,
		`App\Mailer::untyped`:     `App\Mailer::untyped(): mixed`,
		`App\Mailer::$recipients`: `App\Mailer::$recipients: array<int, string>`,
		`App\Mailer::$anything`:   `App\Mailer::$anything: mixed`,
		`App\Mailer::$retries`:    `App\Mailer::$retries: int`,
		`App\Mailer::LIMIT`:       `App\Mailer::LIMIT`,
		`App\Suit::Hearts`:        `App\Suit::Hearts`,
		`App\helper`:              `App\helper`,
	} {
		sym := idx.Lookup(fqn)
		if sym == nil {
			t.Errorf("fixture has no %s", fqn)
			continue
		}
		if got := formatDetail(sym); got != want {
			t.Errorf("formatDetail(%s) = %q, want %q", fqn, got, want)
		}
	}

	// Members detached from a class still read sensibly.
	for _, tc := range []struct {
		sym  symbols.Symbol
		want string
	}{
		{symbols.Symbol{Kind: symbols.KindMethod, Name: "run", Params: []symbols.ParamInfo{{Name: "$a"}}, ReturnType: types.Share("void")}, "run($a): void"},
		{symbols.Symbol{Kind: symbols.KindProperty, Name: "$x", Type: types.Share("int")}, "int"},
		{symbols.Symbol{Kind: symbols.KindConstant, Name: "PI", FQN: `Math\PI`}, `Math\PI`},
	} {
		if got := formatDetail(&tc.sym); got != tc.want {
			t.Errorf("formatDetail(%s) = %q, want %q", tc.sym.Name, got, tc.want)
		}
	}
}

func TestSymKind(t *testing.T) {
	for kind, want := range map[symbols.SymbolKind]protocol.CompletionItemKind{
		symbols.KindClass:     protocol.CompletionItemKindClass,
		symbols.KindInterface: protocol.CompletionItemKindInterface,
		symbols.KindEnum:      protocol.CompletionItemKindEnum,
		symbols.KindFunction:  protocol.CompletionItemKindFunction,
		symbols.KindMethod:    protocol.CompletionItemKindMethod,
		symbols.KindProperty:  protocol.CompletionItemKindProperty,
		symbols.KindConstant:  protocol.CompletionItemKindConstant,
		symbols.KindEnumCase:  protocol.CompletionItemKindEnumMember,
		symbols.KindTrait:     protocol.CompletionItemKindText,
	} {
		if got := symKind(kind); got != want {
			t.Errorf("symKind(%v) = %v, want %v", kind, got, want)
		}
	}
}
