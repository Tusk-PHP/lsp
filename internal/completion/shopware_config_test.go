package completion

import (
	"slices"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/container"
	frameworkshopware "github.com/Tusk-PHP/lsp/internal/framework/shopware"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

func TestShopwareConfigKeyCompletion(t *testing.T) {
	root, idx, uri, src := shopwareConfigShop(t)
	p := NewProvider(idx, container.NewContainerAnalyzer(idx, root, "shopware"), "shopware")
	p.SetShopwareConfig(frameworkshopware.NewConfigKeys(root))

	pos := shopwareConfigAt(t, src, "'SwagExample.config.', 'sales", len("'SwagExample.config."))
	items := p.GetCompletions(uri, src, pos)
	var labels []string
	for _, item := range items {
		labels = append(labels, item.Label)
	}
	if want := []string{"SwagExample.config.apiKey", "SwagExample.config.countryId", "SwagExample.config.perPage"}; !slices.Equal(labels, want) {
		t.Fatalf("labels = %v, want %v, from both cards", labels, want)
	}
	typed := protocol.Range{Start: protocol.Position{Line: pos.Line, Character: pos.Character - len("SwagExample.config.")}, End: pos}
	apiKey, perPage := items[0], items[2]
	if apiKey.Detail != "text" || apiKey.Kind != protocol.CompletionItemKindProperty {
		t.Errorf("apiKey, which has no label, = %+v", apiKey)
	}
	if perPage.Detail != "int · Products per page" || perPage.TextEdit == nil || perPage.TextEdit.Range != typed || perPage.TextEdit.NewText != "SwagExample.config.perPage" {
		t.Errorf("perPage = %+v, want it to replace the typed key", perPage)
	}

	core := p.GetCompletions(uri, src, shopwareConfigAt(t, src, "'core.basicInformation.email'", len("'core.")))
	if len(core) != 1 || core[0].Label != "core.basicInformation.email" {
		t.Errorf("core keys = %+v", core)
	}
}

// Without Shopware's settings, a key argument gets no keys.
func TestShopwareConfigKeyCompletionNeedsShopware(t *testing.T) {
	root, idx, uri, src := shopwareConfigShop(t)
	p := NewProvider(idx, container.NewContainerAnalyzer(idx, root, "symfony"), "symfony")
	for _, item := range p.GetCompletions(uri, src, shopwareConfigAt(t, src, "'SwagExample.config.', 'sales", len("'SwagExample.config."))) {
		if item.Label == "SwagExample.config.apiKey" {
			t.Fatal("a Symfony project was offered Shopware settings")
		}
	}
}
