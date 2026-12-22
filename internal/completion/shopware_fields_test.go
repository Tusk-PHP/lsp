package completion

import (
	"slices"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/container"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

func TestShopwareFieldCompletion(t *testing.T) {
	for name, tt := range map[string]struct {
		body, at string
		want     []protocol.CompletionItem
	}{
		"an association": {"$criteria->addAssociation('manu');", "manu", []protocol.CompletionItem{
			{Label: "manufacturer", Kind: protocol.CompletionItemKindReference, Detail: "ManyToOneAssociationField → product_manufacturer"},
		}},
		"every field, half-typed": {"$criteria->addFilter(new EqualsFilter('", "EqualsFilter('", []protocol.CompletionItem{
			{Label: "manufacturer", Kind: protocol.CompletionItemKindReference, Detail: "ManyToOneAssociationField → product_manufacturer"},
			{Label: "productNumber", Kind: protocol.CompletionItemKindProperty, Detail: "StringField"},
		}},
		"across an association": {"$criteria->addFilter(new EqualsFilter('manufacturer.li', 1));", "manufacturer.li", []protocol.CompletionItem{
			{Label: "link", Kind: protocol.CompletionItemKindProperty, Detail: "StringField"},
		}},
		"entity names": {"$filter = new EqualsFilter('product_', 1);", "product_", []protocol.CompletionItem{
			{Label: "product_manufacturer", Kind: protocol.CompletionItemKindModule, Detail: `Shopware\Core\Content\Product\ManufacturerDefinition`},
		}},
		"nothing known": {"$criteria->addAssociation('nothing.');", "nothing.", nil},
		// The start of a string on an earlier line can't be replaced.
		"over two lines": {"$criteria->addAssociation('\nmanu');", "\nmanu", nil},
	} {
		t.Run(name, func(t *testing.T) {
			idx, ca, src := shopwareFields(t, tt.body)
			p := NewProvider(idx, ca, "shopware")
			pos := shopwareConfigAt(t, src, tt.at, len(tt.at))
			items := p.GetCompletions(shopwareFinderURI, src, pos)
			if len(items) != len(tt.want) {
				t.Fatalf("items = %+v, want %+v", items, tt.want)
			}
			for i, want := range tt.want {
				got := items[i]
				if got.Label != want.Label || got.Kind != want.Kind || got.Detail != want.Detail {
					t.Errorf("item = %+v, want %+v", got, want)
				}
				typed := 0
				for typed < len(tt.at) && tt.at[len(tt.at)-1-typed] != '.' && tt.at[len(tt.at)-1-typed] != '\'' {
					typed++
				}
				start := protocol.Position{Line: pos.Line, Character: pos.Character - typed}
				if got.TextEdit == nil || got.TextEdit.NewText != want.Label || got.TextEdit.Range != (protocol.Range{Start: start, End: pos}) {
					t.Errorf("edit = %+v, want the last segment replaced", got.TextEdit)
				}
			}
		})
	}
}

func TestShopwareFieldsOnlyInShopware(t *testing.T) {
	idx, _, src := shopwareFields(t, "$criteria->addAssociation('manu');")
	p := NewProvider(idx, container.NewContainerAnalyzer(idx, t.TempDir(), "symfony"), "symfony")
	items := p.GetCompletions(shopwareFinderURI, src, shopwareConfigAt(t, src, "manu'", 4))
	if slices.ContainsFunc(items, func(i protocol.CompletionItem) bool { return i.Label == "manufacturer" }) {
		t.Error("a DAL field was offered outside Shopware")
	}
}

func BenchmarkShopwareFieldCompletion(b *testing.B) {
	idx, ca, src := shopwareFields(b, "$criteria->addFilter(new EqualsFilter('manufacturer.product.manufacturer.li', 1));")
	p := NewProvider(idx, ca, "shopware")
	pos := protocol.Position{Line: 10, Character: len("$criteria->addFilter(new EqualsFilter('manufacturer.product.manufacturer.li")}
	b.ReportAllocs()
	for b.Loop() {
		if items := p.GetCompletions(shopwareFinderURI, src, pos); len(items) != 1 {
			b.Fatalf("items = %+v", items)
		}
	}
}
