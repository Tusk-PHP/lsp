package analyzer

import (
	"path/filepath"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/container"
	frameworkshopware "github.com/Tusk-PHP/lsp/internal/framework/shopware"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestDefinitionShopwareConfigKey(t *testing.T) {
	root, idx, uri, src := shopwareConfigShop(t)
	a := NewAnalyzer(idx, container.NewContainerAnalyzer(idx, root, "shopware"))
	a.SetShopwareConfig(frameworkshopware.NewConfigKeys(root))

	pluginXML := symbols.PathToURI(filepath.Join(root, "custom/plugins/SwagExample/src/Resources/config/config.xml"))
	coreXML := symbols.PathToURI(filepath.Join(root, "vendor/shopware/core/System/Resources/config/basicInformation.xml"))
	cases := []struct {
		anchor string
		want   *protocol.Location
	}{
		// perPage is in the second card.
		{"'SwagExample.config.perPage'", &protocol.Location{URI: pluginXML, Range: protocol.Range{
			Start: protocol.Position{Line: 12, Character: 18}, End: protocol.Position{Line: 12, Character: 25}}}},
		{"'core.basicInformation.email'", &protocol.Location{URI: coreXML, Range: protocol.Range{
			Start: protocol.Position{Line: 3, Character: 18}, End: protocol.Position{Line: 3, Character: 23}}}},
		// An undeclared key goes nowhere, rather than to another definition.
		{"'SwagExample.config.missing'", nil},
	}
	for _, tc := range cases {
		loc := a.FindDefinition(uri, src, shopwareConfigAt(t, src, tc.anchor, 5))
		if tc.want == nil {
			if loc != nil {
				t.Errorf("%s: definition = %+v, want none", tc.anchor, loc)
			}
			continue
		}
		if loc == nil || *loc != *tc.want {
			t.Errorf("%s: definition = %+v, want %+v", tc.anchor, loc, tc.want)
		}
	}
}
