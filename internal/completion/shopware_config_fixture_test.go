package completion

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// shopwareConfigShop writes a shop whose plugin's config.xml has two cards
// and whose core declares basicInformation.email, and indexes
// SystemConfigService and a class that reads settings through it.
func shopwareConfigShop(t *testing.T) (root string, idx *symbols.Index, uri, src string) {
	t.Helper()
	root = t.TempDir()
	files := map[string]string{
		"custom/plugins/SwagExample/composer.json": `{"type": "shopware-platform-plugin", "extra": {"shopware-plugin-class": "Swag\\Example\\SwagExample"}}`,
		"custom/plugins/SwagExample/src/Resources/config/config.xml": `<config>
    <card>
        <input-field>
            <name>apiKey</name>
        </input-field>
    </card>
    <card>
        <component name="sw-entity-single-select">
            <name>countryId</name>
            <label>Country</label>
        </component>
        <input-field type="int">
            <name>perPage</name>
            <label>Products per page</label>
            <defaultValue>24</defaultValue>
        </input-field>
    </card>
</config>
`,
		"vendor/shopware/core/System/Resources/config/basicInformation.xml": `<config>
    <card>
        <input-field>
            <name>email</name>
        </input-field>
    </card>
</config>
`,
	}
	for rel, content := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	idx = symbols.NewIndex()
	idx.IndexFile("file:///vendor/SystemConfigService.php", `<?php
namespace Shopware\Core\System\SystemConfig;
class SystemConfigService {
    public function get(string $key, ?string $salesChannelId = null) {}
    public function getInt(string $key, ?string $salesChannelId = null): int {}
}
`)
	src = `<?php
namespace Swag\Example;
use Shopware\Core\System\SystemConfig\SystemConfigService;
class Listing {
    public function __construct(private SystemConfigService $config) {}
    public function run(): void {
        $this->config->getInt('SwagExample.config.perPage');
        $this->config->get('SwagExample.config.countryId');
        $this->config->get('core.basicInformation.email');
        $this->config->get('SwagExample.config.missing');
        $this->config->get('SwagExample.config.', 'salesChannelId');
        $this->config->get($key);
    }
}
`
	uri = symbols.PathToURI(filepath.Join(root, "custom/plugins/SwagExample/src/Listing.php"))
	idx.IndexFile(uri, src)
	return root, idx, uri, src
}

// shopwareConfigAt is the position offset bytes into anchor in src.
func shopwareConfigAt(t *testing.T, src, anchor string, offset int) protocol.Position {
	t.Helper()
	i := strings.Index(src, anchor)
	if i < 0 {
		t.Fatalf("%q not in source", anchor)
	}
	i += offset
	return protocol.Position{Line: strings.Count(src[:i], "\n"), Character: i - strings.LastIndex(src[:i], "\n") - 1}
}
