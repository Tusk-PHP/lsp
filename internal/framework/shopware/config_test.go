package shopware

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/ast"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

const twoCardConfig = `<?xml version="1.0" encoding="UTF-8"?>
<config xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
    <card>
        <title>Basic</title>
        <input-field>
            <name>apiKey</name>
            <label>API key</label>
            <label lang="de-DE">API-Schlüssel</label>
        </input-field>
    </card>
    <card>
        <title>Display</title>
        <input-field type="int">
            <name>perPage</name>
            <label lang="de-DE">Pro Seite</label>
            <label lang="en-GB">Per page</label>
            <defaultValue>24</defaultValue>
        </input-field>
        <component name="sw-entity-single-select">
            <name>
                countryId
            </name>
            <entity>country</entity>
            <label>Country</label>
        </component>
    </card>
</config>
`

// shopFixture lays out a shop with a plugin in custom/plugins and core's
// System config in vendor/.
func shopFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "composer.json"), `{"require": {"shopware/core": "6.7.*"}}`)
	plugin := filepath.Join(root, "custom", "plugins", "SwagExample")
	writeFile(t, filepath.Join(plugin, "composer.json"), `{
		"name": "swag/example",
		"type": "shopware-platform-plugin",
		"autoload": {"psr-4": {"Swag\\Example\\": "src/"}},
		"extra": {"shopware-plugin-class": "Swag\\Example\\SwagExample"}
	}`)
	writeFile(t, filepath.Join(plugin, "src", "Resources", "config", "config.xml"), twoCardConfig)
	writeFile(t, filepath.Join(root, "vendor", "shopware", "core", "System", "Resources", "config", "basicInformation.xml"), `<?xml version="1.0"?>
<config>
    <card>
        <title>Basic information</title>
        <input-field type="bool">
            <name>familyFriendly</name>
            <label>Family friendly shop</label>
            <defaultValue>true</defaultValue>
        </input-field>
    </card>
</config>
`)
	return root
}

func TestConfigKeysReadPluginAndCoreFields(t *testing.T) {
	root := shopFixture(t)
	keys := NewConfigKeys(root)

	var got []string
	for _, f := range keys.Matching("") {
		got = append(got, f.Key)
	}
	want := []string{
		"SwagExample.config.apiKey",
		"SwagExample.config.countryId",
		"SwagExample.config.perPage",
		"core.basicInformation.familyFriendly",
	}
	if len(got) != len(want) {
		t.Fatalf("keys = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("keys = %v, want %v", got, want)
		}
	}

	perPage := keys.Find("SwagExample.config.perPage")
	if perPage == nil || perPage.Type != "int" || perPage.Label != "Per page" || perPage.Default != "24" {
		t.Fatalf("perPage = %+v, want an int labelled Per page, defaulting to 24", perPage)
	}
	wantURI := symbols.PathToURI(filepath.Join(root, "custom", "plugins", "SwagExample", "src", "Resources", "config", "config.xml"))
	if perPage.URI != wantURI {
		t.Errorf("perPage.URI = %q, want %q", perPage.URI, wantURI)
	}
	if want := (textpos.Range{Start: textpos.Position{Line: 13, Character: 18}, End: textpos.Position{Line: 13, Character: 25}}); perPage.Range != want {
		t.Errorf("perPage.Range = %+v, want %+v", perPage.Range, want)
	}

	apiKey := keys.Find("SwagExample.config.apiKey")
	if apiKey == nil || apiKey.Type != "text" || apiKey.Label != "API key" {
		t.Fatalf("apiKey = %+v, want a text field labelled API key", apiKey)
	}
	country := keys.Find("SwagExample.config.countryId")
	if country == nil || !country.Component || country.Type != "sw-entity-single-select" || country.Label != "Country" {
		t.Fatalf("countryId = %+v, want an sw-entity-single-select component labelled Country", country)
	}
	if want := (textpos.Range{Start: textpos.Position{Line: 20, Character: 16}, End: textpos.Position{Line: 20, Character: 25}}); country.Range != want {
		t.Errorf("countryId.Range = %+v, want %+v", country.Range, want)
	}

	core := keys.Find("core.basicInformation.familyFriendly")
	if core == nil || core.Type != "bool" || core.Default != "true" {
		t.Fatalf("core field = %+v, want a bool defaulting to true", core)
	}
	if got := keys.Matching("SwagExample.config.p"); len(got) != 1 || got[0].Key != "SwagExample.config.perPage" {
		t.Errorf("Matching(SwagExample.config.p) = %v, want perPage only", got)
	}
}

func TestConfigKeysPluginOpenedOnItsOwnAndInVendor(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "composer.json"), `{
		"type": "shopware-platform-plugin",
		"autoload": {"psr-4": {"Acme\\": ["lib/"]}},
		"extra": {"shopware-plugin-class": "Acme\\Plugin\\AcmeShipping"}
	}`)
	writeFile(t, filepath.Join(root, "lib", "Plugin", "Resources", "config", "config.xml"),
		`<config><card><input-field><name>carrier</name></input-field></card></config>`)
	writeFile(t, filepath.Join(root, "vendor", "composer", "installed.json"), `{"packages": [{
		"name": "store/paypal",
		"type": "shopware-platform-plugin",
		"install-path": "../store/paypal",
		"autoload": {"psr-4": {"Store\\PayPal\\": "src/"}},
		"extra": {"shopware-plugin-class": "Store\\PayPal\\StorePayPal"}
	}]}`)
	writeFile(t, filepath.Join(root, "vendor", "store", "paypal", "src", "Resources", "config", "config.xml"),
		`<config><tab><card><input-field type="password"><name>secret</name></input-field></card></tab></config>`)

	keys := NewConfigKeys(root)
	if keys.Find("AcmeShipping.config.carrier") == nil {
		t.Errorf("the root plugin's field isn't read from the folder of its class")
	}
	if f := keys.Find("StorePayPal.config.secret"); f == nil || f.Type != "password" {
		t.Errorf("the vendor plugin's field in a tab = %+v, want a password field", f)
	}
}

func TestConfigKeysFilesChangedRereadsConfig(t *testing.T) {
	root := shopFixture(t)
	keys := NewConfigKeys(root)
	if keys.Find("SwagExample.config.apiKey") == nil {
		t.Fatal("apiKey isn't read")
	}
	path := filepath.Join(root, "custom", "plugins", "SwagExample", "src", "Resources", "config", "config.xml")
	writeFile(t, path, `<config><card><input-field><name>token</name></input-field></card></config>`)

	keys.FilesChanged([]string{filepath.Join(root, "src", "Other.php")})
	if keys.Find("SwagExample.config.token") != nil {
		t.Fatal("an unrelated change re-read the settings")
	}
	keys.FilesChanged([]string{path})
	if keys.Find("SwagExample.config.token") == nil || keys.Find("SwagExample.config.apiKey") != nil {
		t.Error("a change to config.xml didn't re-read it")
	}

	core := filepath.Join(root, "vendor", "shopware", "core", "System", "Resources", "config", "cart.xml")
	writeFile(t, core, `<config><card><input-field type="int"><name>maxQuantity</name></input-field></card></config>`)
	keys.FilesChanged([]string{core})
	if keys.Find("core.cart.maxQuantity") == nil {
		t.Error("a new core config file isn't read")
	}
}

func TestParseConfigXMLSkipsOtherDocuments(t *testing.T) {
	if _, ok := parseConfigXML(`<container><services/></container>`, "file:///x.xml", "X.config."); ok {
		t.Error("a services file was read as a config file")
	}
}

func TestConfigKeyArg(t *testing.T) {
	receiver := &ast.Variable{}
	service := func(ast.Expr) []string { return []string{`\` + systemConfigService} }
	other := func(ast.Expr) []string { return []string{`App\Settings`} }
	either := func(ast.Expr) []string { return []string{`App\Settings`, systemConfigService} }
	untyped := func(ast.Expr) []string { return nil }
	cases := []struct {
		name string
		arg  ast.CallArg
		typ  func(ast.Expr) []string
		want bool
	}{
		{"get", ast.CallArg{Method: "get", Receiver: receiver, Value: ast.ArgString, Text: "A.config.b", Partial: "A.con"}, service, true},
		{"getBool", ast.CallArg{Method: "getBool", Receiver: receiver, Value: ast.ArgString}, service, true},
		{"delete", ast.CallArg{Method: "delete", Receiver: receiver, Value: ast.ArgString}, service, true},
		{"named key", ast.CallArg{Method: "set", Receiver: receiver, Value: ast.ArgString, Index: 1, Name: "key"}, service, true},
		{"sales channel argument", ast.CallArg{Method: "get", Receiver: receiver, Value: ast.ArgString, Index: 1}, service, false},
		{"getDomain", ast.CallArg{Method: "getDomain", Receiver: receiver, Value: ast.ArgString}, service, false},
		{"receiver of several classes", ast.CallArg{Method: "get", Receiver: receiver, Value: ast.ArgString}, either, true},
		{"untyped receiver", ast.CallArg{Method: "get", Receiver: receiver, Value: ast.ArgString}, untyped, false},
		{"other receiver", ast.CallArg{Method: "get", Receiver: receiver, Value: ast.ArgString}, other, false},
		{"static", ast.CallArg{Method: "get", Receiver: receiver, Static: true, Value: ast.ArgString}, service, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, ok := ConfigKeyArg(nil, tc.arg, tc.typ)
			if ok != tc.want {
				t.Fatalf("ConfigKeyArg = %v, want %v", ok, tc.want)
			}
			if ok && (ctx.Key != tc.arg.Text || ctx.Partial != tc.arg.Partial) {
				t.Errorf("ctx = %+v, want the argument's text and partial", ctx)
			}
		})
	}
}

func TestConfigKeysNilAndEmpty(t *testing.T) {
	var keys *ConfigKeys
	keys.Invalidate()
	keys.FilesChanged([]string{"/x/config.xml"})
	if keys.Matching("") != nil || keys.Find("A.config.b") != nil {
		t.Error("a nil ConfigKeys answered")
	}
	if NewConfigKeys(shopFixture(t)).Find("") != nil {
		t.Error("the empty key was found")
	}
}

// Broken and unrelated entries are skipped, and the shop's own plugin wins
// over the same plugin installed in vendor/.
func TestConfigKeysSkipWhatIsNoPluginConfig(t *testing.T) {
	root := shopFixture(t)
	plugins := filepath.Join(root, "custom", "plugins")
	writeFile(t, filepath.Join(plugins, "README.md"), "not a plugin")
	writeFile(t, filepath.Join(plugins, "Broken", "composer.json"), "{")
	writeFile(t, filepath.Join(plugins, "Library", "composer.json"), `{"type": "library"}`)
	writeFile(t, filepath.Join(plugins, "NoClass", "composer.json"), `{"type": "shopware-platform-plugin"}`)
	writeFile(t, filepath.Join(plugins, "NoConfig", "composer.json"), `{"extra": {"shopware-plugin-class": "No\\Config\\NoConfig"}}`)
	writeFile(t, filepath.Join(plugins, "NotXML", "composer.json"), `{"extra": {"shopware-plugin-class": "Not\\Xml\\NotXml"}}`)
	writeFile(t, filepath.Join(plugins, "NotXML", "src", "Resources", "config", "config.xml"), `<container><services/></container>`)
	writeFile(t, filepath.Join(root, "vendor", "composer", "installed.json"), `{"packages": [
		{"name": "acme/lib", "type": "library", "install-path": "../acme/lib"},
		{"name": "swag/example", "type": "shopware-platform-plugin", "install-path": "../swag/example",
		 "extra": {"shopware-plugin-class": "Swag\\Example\\SwagExample"}}
	]}`)
	vendorConfig := filepath.Join(root, "vendor", "swag", "example", "src", "Resources", "config", "config.xml")
	writeFile(t, vendorConfig, `<config><card><input-field><name>apiKey</name></input-field><input-field><name>vendorOnly</name></input-field></card></config>`)
	core := filepath.Join(root, "vendor", "shopware", "core", "System", "Resources", "config")
	writeFile(t, filepath.Join(core, "README.md"), "")
	writeFile(t, filepath.Join(core, "nested.xml", "x"), "")

	keys := NewConfigKeys(root)
	if f := keys.Find("SwagExample.config.apiKey"); f == nil || f.URI == symbols.PathToURI(vendorConfig) {
		t.Errorf("apiKey = %+v, want the shop's own plugin's", f)
	}
	if keys.Find("SwagExample.config.vendorOnly") == nil {
		t.Error("a field only the vendor copy declares isn't read")
	}
	var all []string
	for _, f := range keys.Matching("") {
		all = append(all, f.Key)
	}
	if len(all) != 5 {
		t.Errorf("keys = %v, want the fixture's four and vendorOnly", all)
	}
}

func TestConfigKeysUnreadableInstalledJSON(t *testing.T) {
	root := shopFixture(t)
	writeFile(t, filepath.Join(root, "vendor", "composer", "installed.json"), `[]`)
	if NewConfigKeys(root).Find("SwagExample.config.apiKey") == nil {
		t.Error("a legacy installed.json stopped the plugins being read")
	}
}

func TestPluginClassDir(t *testing.T) {
	raw := func(s string) json.RawMessage { return json.RawMessage(s) }
	cases := []struct {
		name string
		psr4 map[string]json.RawMessage
		want string
	}{
		{"no autoload", nil, "/p/src"},
		{"longest prefix", map[string]json.RawMessage{`Acme\`: raw(`"lib/"`), `Acme\Shop\`: raw(`"src/"`)}, "/p/src/Plugin"},
		{"other namespace", map[string]json.RawMessage{`Other\`: raw(`"other/"`)}, "/p/src"},
		{"bad path", map[string]json.RawMessage{`Acme\`: raw(`1`)}, "/p/src"},
		{"empty prefix", map[string]json.RawMessage{``: raw(`["classes/"]`)}, "/p/classes/Acme/Shop/Plugin"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := pluginClassDir("/p", `Acme\Shop\Plugin\AcmeShop`, tc.psr4); got != filepath.FromSlash(tc.want) {
				t.Errorf("pluginClassDir = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestConfigKeysIgnoreUnrelatedXML(t *testing.T) {
	root := shopFixture(t)
	keys := NewConfigKeys(root)
	if keys.Find("SwagExample.config.apiKey") == nil {
		t.Fatal("apiKey isn't read")
	}
	path := filepath.Join(root, "custom", "plugins", "SwagExample", "src", "Resources", "config", "config.xml")
	writeFile(t, path, `<config><card><input-field><name>token</name></input-field></card></config>`)
	keys.FilesChanged([]string{filepath.Join(root, "config", "services.xml")})
	if keys.Find("SwagExample.config.apiKey") == nil {
		t.Error("a services.xml change re-read the settings")
	}
}

func TestParseConfigXMLToleratesStrayEndTags(t *testing.T) {
	fields, ok := parseConfigXML(`<config><card><input-field><name>a</name></input-field></card></config></extra>`, "file:///c.xml", "P.config.")
	if !ok || len(fields) != 1 || fields[0].Key != "P.config.a" {
		t.Errorf("fields = %v, %v", fields, ok)
	}
}
