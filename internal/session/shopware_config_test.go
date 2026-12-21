package session

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// A small Shopware shop: a plugin whose config.xml has two cards, core's
// basicInformation.xml in vendor/, and a subscriber that reads both
// through SystemConfigService.
var shopwareShop = map[string]string{
	"composer.json": `{"require": {"shopware/core": "6.7.*"}}`,
	"custom/plugins/SwagExample/composer.json": `{
		"name": "swag/example",
		"type": "shopware-platform-plugin",
		"autoload": {"psr-4": {"Swag\\Example\\": "src/"}},
		"extra": {"shopware-plugin-class": "Swag\\Example\\SwagExample"}
	}`,
	"custom/plugins/SwagExample/src/Resources/config/config.xml": `<?xml version="1.0" encoding="UTF-8"?>
<config xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
    <card>
        <title>Basic</title>
        <input-field>
            <name>apiKey</name>
            <label>API key</label>
        </input-field>
    </card>
    <card>
        <title>Display</title>
        <input-field type="int">
            <name>perPage</name>
            <label>Products per page</label>
            <defaultValue>24</defaultValue>
        </input-field>
    </card>
</config>
`,
	"vendor/shopware/core/System/Resources/config/basicInformation.xml": `<?xml version="1.0" encoding="UTF-8"?>
<config>
    <card>
        <title>Basic information</title>
        <input-field>
            <name>email</name>
            <label>Shop owner's email address</label>
        </input-field>
    </card>
</config>
`,
	"lib/SystemConfigService.php": `<?php
namespace Shopware\Core\System\SystemConfig;
class SystemConfigService {
    public function get(string $key, ?string $salesChannelId = null) {}
    public function getInt(string $key, ?string $salesChannelId = null): int {}
    public function set(string $key, $value, ?string $salesChannelId = null): void {}
}
`,
	"custom/plugins/SwagExample/src/Subscriber/Listing.php": `<?php
namespace Swag\Example\Subscriber;
use Shopware\Core\System\SystemConfig\SystemConfigService;
class Listing {
    public function __construct(private SystemConfigService $config) {}
    public function onListing(): void {
        $this->config->getInt('SwagExample.config.perPage');
        $this->config->get('core.basicInformation.email');
        $this->config->set('SwagExample.config.');
        $this->config->get('core.basic');
    }
}
`,
}

const shopwareListing = "custom/plugins/SwagExample/src/Subscriber/Listing.php"

func openShop(t *testing.T) (*Session, string) {
	t.Helper()
	root := t.TempDir()
	for name, content := range shopwareShop {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Open(context.Background(), root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	return s, root
}

func completionLabels(items []protocol.CompletionItem) []string {
	labels := make([]string, len(items))
	for i, item := range items {
		labels[i] = item.Label
	}
	return labels
}

func TestShopwareConfigKeyCompletion(t *testing.T) {
	s, root := openShop(t)
	if s.ws.Framework != "shopware" {
		t.Fatalf("framework = %q, want shopware", s.ws.Framework)
	}
	uri := symbols.PathToURI(filepath.Join(root, shopwareListing))
	src := shopwareShop[shopwareListing]

	plugin := s.Completion().GetCompletions(uri, src, positionOf(t, src, "'SwagExample.config.')", len("'SwagExample.config.")))
	if got, want := completionLabels(plugin), []string{"SwagExample.config.apiKey", "SwagExample.config.perPage"}; !slices.Equal(got, want) {
		t.Errorf("plugin keys = %v, want %v, from both cards", got, want)
	}
	if len(plugin) == 2 && (plugin[1].Detail != "int · Products per page" || plugin[1].TextEdit == nil || plugin[1].TextEdit.NewText != "SwagExample.config.perPage") {
		t.Errorf("perPage item = %+v", plugin[1])
	}

	core := s.Completion().GetCompletions(uri, src, positionOf(t, src, "'core.basic')", len("'core.basic")))
	if got, want := completionLabels(core), []string{"core.basicInformation.email"}; !slices.Equal(got, want) {
		t.Errorf("core keys = %v, want %v", got, want)
	}
}

func TestShopwareConfigKeyDefinitionAndHover(t *testing.T) {
	s, root := openShop(t)
	uri := symbols.PathToURI(filepath.Join(root, shopwareListing))
	src := shopwareShop[shopwareListing]

	// perPage is in the plugin's second card.
	perPage := positionOf(t, src, "SwagExample.config.perPage", 3)
	loc := s.Analyzer().FindDefinition(uri, src, perPage)
	wantURI := symbols.PathToURI(filepath.Join(root, "custom/plugins/SwagExample/src/Resources/config/config.xml"))
	if loc == nil || loc.URI != wantURI || loc.Range.Start != (protocol.Position{Line: 12, Character: 18}) {
		t.Errorf("definition of the plugin key = %+v, want <name>perPage</name> in its config.xml", loc)
	}
	h := s.Hover().GetHover(uri, src, perPage)
	if h == nil {
		t.Fatal("no hover on the plugin key")
	}
	for _, want := range []string{"SwagExample.config.perPage", "`int`", "Products per page", "Default: `24`"} {
		if !strings.Contains(h.Contents.Value, want) {
			t.Errorf("hover = %q, want it to hold %q", h.Contents.Value, want)
		}
	}

	email := positionOf(t, src, "core.basicInformation.email", 6)
	loc = s.Analyzer().FindDefinition(uri, src, email)
	wantURI = symbols.PathToURI(filepath.Join(root, "vendor/shopware/core/System/Resources/config/basicInformation.xml"))
	if loc == nil || loc.URI != wantURI || loc.Range.Start != (protocol.Position{Line: 5, Character: 18}) {
		t.Errorf("definition of the core key = %+v, want <name>email</name> in basicInformation.xml", loc)
	}
	if h := s.Hover().GetHover(uri, src, email); h == nil || !strings.Contains(h.Contents.Value, "Shop owner's email address") {
		t.Errorf("hover of the core key = %+v", h)
	}
}

// Outside SystemConfigService, a string that looks like a key is left alone.
func TestShopwareConfigKeysNeedSystemConfigService(t *testing.T) {
	s, root := openShop(t)
	src := `<?php
class Other { public function get(string $key) {} }
function run(Other $o) { $o->get('SwagExample.config.'); }
`
	uri := symbols.PathToURI(filepath.Join(root, "src/Other.php"))
	for _, item := range s.Completion().GetCompletions(uri, src, positionOf(t, src, "config.')", len("config."))) {
		if strings.HasPrefix(item.Label, "SwagExample.config.") {
			t.Fatalf("offered %q on a receiver that isn't SystemConfigService", item.Label)
		}
	}
}
