package analyzer

import (
	"strings"
	"testing"
)

func TestShopwareFieldDefinition(t *testing.T) {
	for name, tt := range map[string]struct {
		body, at string
		offset   int
		want     string // the text at the definition, "" for none
	}{
		"a field":               {"$criteria->addFilter(new EqualsFilter('productNumber', 1));", "productNumber", 3, "'productNumber'"},
		"an association":        {"$criteria->addAssociation('manufacturer.product');", "manufacturer.product", 2, "'manufacturer'"},
		"across an association": {"$criteria->addAssociation('manufacturer.product');", "manufacturer.product", 15, "'product'"},
		"an entity name":        {"$criteria->addFilter(new EqualsFilter('product.productNumber', 1));", "product.productNumber", 2, "ProductDefinition"},
		"an unknown field":      {"$criteria->addAssociation('nothing');", "nothing", 2, ""},
	} {
		t.Run(name, func(t *testing.T) {
			idx, ca, src := shopwareFields(t, tt.body)
			loc := NewAnalyzer(idx, ca).FindDefinition(shopwareFinderURI, src, shopwareConfigAt(t, src, tt.at, tt.offset))
			if tt.want == "" {
				if loc != nil {
					t.Errorf("definition = %+v, want none", loc)
				}
				return
			}
			if loc == nil || loc.URI != shopwareProductURI {
				t.Fatalf("definition = %+v", loc)
			}
			line := strings.Split(shopwareProductDefinitions, "\n")[loc.Range.Start.Line]
			if got := line[loc.Range.Start.Character:loc.Range.End.Character]; !strings.Contains(got, tt.want) {
				t.Errorf("definition is %q, want %q", got, tt.want)
			}
		})
	}
}
