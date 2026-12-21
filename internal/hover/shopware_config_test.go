package hover

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/container"
	frameworkshopware "github.com/Tusk-PHP/lsp/internal/framework/shopware"
	"github.com/Tusk-PHP/lsp/internal/protocol"
)

func TestShopwareConfigKeyHover(t *testing.T) {
	root, idx, uri, src := shopwareConfigShop(t)
	p := NewProvider(idx, container.NewContainerAnalyzer(idx, root, "shopware"), "shopware")
	p.SetShopwareConfig(frameworkshopware.NewConfigKeys(root))

	pos := shopwareConfigAt(t, src, "'SwagExample.config.perPage'", 5)
	h := p.GetHover(uri, src, pos)
	if h == nil {
		t.Fatal("no hover on perPage")
	}
	want := "```php\n(setting) SwagExample.config.perPage\n```\n\n`int` input-field: Products per page\n\nDefault: `24`\n\nDeclared in `config.xml`"
	if h.Contents.Value != want {
		t.Errorf("hover = %q, want %q", h.Contents.Value, want)
	}
	start := protocol.Position{Line: pos.Line, Character: pos.Character - 4}
	if wantRange := (protocol.Range{Start: start, End: protocol.Position{Line: pos.Line, Character: start.Character + len("SwagExample.config.perPage")}}); h.Range == nil || *h.Range != wantRange {
		t.Errorf("range = %+v, want the key %+v", h.Range, wantRange)
	}

	country := p.GetHover(uri, src, shopwareConfigAt(t, src, "'SwagExample.config.countryId'", 5))
	if country == nil || !strings.Contains(country.Contents.Value, "`sw-entity-single-select` component: Country") || strings.Contains(country.Contents.Value, "Default") {
		t.Errorf("component hover = %+v", country)
	}
	email := p.GetHover(uri, src, shopwareConfigAt(t, src, "'core.basicInformation.email'", 5))
	if email == nil || !strings.HasSuffix(email.Contents.Value, "`text` input-field\n\nDeclared in `basicInformation.xml`") {
		t.Errorf("unlabelled core hover = %+v", email)
	}
}

func TestShopwareConfigKeyHoverNone(t *testing.T) {
	root, idx, uri, src := shopwareConfigShop(t)
	p := NewProvider(idx, container.NewContainerAnalyzer(idx, root, "shopware"), "shopware")
	p.SetShopwareConfig(frameworkshopware.NewConfigKeys(root))
	for name, pos := range map[string]protocol.Position{
		"undeclared key":   shopwareConfigAt(t, src, "'SwagExample.config.missing'", 5),
		"sales channel id": shopwareConfigAt(t, src, "'salesChannelId'", 3),
		"not in a call":    shopwareConfigAt(t, src, "class Listing", 2),
	} {
		if h := p.GetHover(uri, src, pos); h != nil && strings.Contains(h.Contents.Value, "(setting)") {
			t.Errorf("%s: hover = %q", name, h.Contents.Value)
		}
	}
	unset := NewProvider(idx, container.NewContainerAnalyzer(idx, root, "symfony"), "symfony")
	if h := unset.GetHover(uri, src, shopwareConfigAt(t, src, "'SwagExample.config.perPage'", 5)); h != nil && strings.Contains(h.Contents.Value, "(setting)") {
		t.Errorf("hover without Shopware settings = %q", h.Contents.Value)
	}
}
