package session

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/rule"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// A small Magento store: app/etc/di.xml prefers Request\Http for
// RequestInterface, and a module wires a plugin and an object argument.
var magentoStore = map[string]string{
	"bin/magento": "",
	"app/etc/di.xml": `<?xml version="1.0"?>
<config xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
    <preference for="Magento\Framework\App\RequestInterface" type="Magento\Framework\App\Request\Http" />
</config>
`,
	"app/code/Shop/Catalog/etc/di.xml": `<?xml version="1.0"?>
<config xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
    <type name="Shop\Catalog\Model\Repository">
        <plugin name="sync" type="Shop\Catalog\Plugin\Sync" />
    </type>
    <type name="Shop\Catalog\Controller\View">
        <arguments>
            <argument name="sync" xsi:type="object">\Shop\Catalog\Plugin\Sync</argument>
        </arguments>
    </type>
</config>
`,
	"lib/RequestInterface.php": `<?php
namespace Magento\Framework\App;
interface RequestInterface { public function getParam($key); }
`,
	"lib/Http.php": `<?php
namespace Magento\Framework\App\Request;
class Http implements \Magento\Framework\App\RequestInterface {
    public function getParam($key) {}
    /** @return bool */
    public function isAjax() {}
}
`,
	"app/code/Shop/Catalog/Model/Repository.php": `<?php
namespace Shop\Catalog\Model;
class Repository { public function save() {} }
`,
	"app/code/Shop/Catalog/Plugin/Sync.php": `<?php
namespace Shop\Catalog\Plugin;
class Sync { public function afterSave() {} }
`,
	"app/code/Shop/Catalog/Controller/View.php": `<?php
namespace Shop\Catalog\Controller;
use Magento\Framework\App\RequestInterface;
class View {
    private RequestInterface $request;
    public function execute(): void {
        $this->request->isAjax();
        $this->request->isMissing();
    }
}
`,
}

func openStore(t *testing.T, framework string) (*Session, string) {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{".tusk-php.json": `{"framework":"` + framework + `"}`}
	for name, content := range magentoStore {
		files[name] = content
	}
	for name, content := range files {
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

func positionOf(t *testing.T, src, anchor string, offset int) protocol.Position {
	t.Helper()
	i := strings.Index(src, anchor)
	if i < 0 {
		t.Fatalf("%q not in source", anchor)
	}
	i += offset
	return protocol.Position{Line: strings.Count(src[:i], "\n"), Character: i - strings.LastIndex(src[:i], "\n") - 1}
}

// A member an interface doesn't declare is found on the class di.xml
// prefers for it: definition, hover and the unknown-member check agree.
func TestMagentoPreferenceAnswersInterfaceMembers(t *testing.T) {
	s, root := openStore(t, "magento")
	uri := symbols.PathToURI(filepath.Join(root, "app/code/Shop/Catalog/Controller/View.php"))
	src := magentoStore["app/code/Shop/Catalog/Controller/View.php"]
	pos := positionOf(t, src, "isAjax()", 1)

	loc := s.Analyzer().FindDefinition(uri, src, pos)
	if loc == nil || !strings.HasSuffix(loc.URI, "/lib/Http.php") {
		t.Fatalf("definition of isAjax() = %v, want it in Http.php", loc)
	}
	if h := s.Hover().GetHover(uri, src, pos); h == nil || !strings.Contains(h.Contents.Value, "isAjax") {
		t.Errorf("hover of isAjax() = %v", h)
	}
	var unknown []string
	for _, d := range s.AnalyzeAll(uri, src) {
		if d.Code == string(rule.UnknownMember) {
			unknown = append(unknown, d.Message)
		}
	}
	if len(unknown) != 1 || !strings.Contains(unknown[0], "isMissing") {
		t.Errorf("unknown members = %v, want only isMissing", unknown)
	}
}

// Without Magento, di.xml means nothing.
func TestPreferencesAreMagentoOnly(t *testing.T) {
	s, root := openStore(t, "none")
	uri := symbols.PathToURI(filepath.Join(root, "app/code/Shop/Catalog/Controller/View.php"))
	src := magentoStore["app/code/Shop/Catalog/Controller/View.php"]
	if loc := s.Analyzer().FindDefinition(uri, src, positionOf(t, src, "isAjax()", 1)); loc != nil {
		t.Errorf("definition of isAjax() = %v outside Magento", loc)
	}
	plugin := magentoStore["app/code/Shop/Catalog/Plugin/Sync.php"]
	pluginURI := symbols.PathToURI(filepath.Join(root, "app/code/Shop/Catalog/Plugin/Sync.php"))
	for _, loc := range s.Analyzer().FindReferences(pluginURI, plugin, positionOf(t, plugin, "class Sync", 6)) {
		if strings.HasSuffix(loc.URI, ".xml") {
			t.Errorf("reference in %s outside Magento", loc.URI)
		}
	}
}

// References to a class wired only in di.xml list where di.xml names it;
// rename leaves di.xml alone.
func TestMagentoDIMentionsAreReferences(t *testing.T) {
	s, root := openStore(t, "magento")
	plugin := magentoStore["app/code/Shop/Catalog/Plugin/Sync.php"]
	pluginURI := symbols.PathToURI(filepath.Join(root, "app/code/Shop/Catalog/Plugin/Sync.php"))
	diURI := symbols.PathToURI(filepath.Join(root, "app/code/Shop/Catalog/etc/di.xml"))
	di := magentoStore["app/code/Shop/Catalog/etc/di.xml"]
	pos := positionOf(t, plugin, "class Sync", 6)

	var got []protocol.Range
	for _, loc := range s.Analyzer().FindReferences(pluginURI, plugin, pos) {
		if loc.URI == diURI {
			got = append(got, loc.Range)
		}
	}
	want := []protocol.Range{
		rangeOf(t, di, `"Shop\Catalog\Plugin\Sync"`, 1, len(`Shop\Catalog\Plugin\Sync`)),
		rangeOf(t, di, `>\Shop\Catalog\Plugin\Sync<`, 2, len(`Shop\Catalog\Plugin\Sync`)),
	}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("di.xml references = %v, want %v", got, want)
	}

	edit, _ := s.Analyzer().Rename(t.Context(), pluginURI, plugin, pos, "Synchronizer", nil)
	if edit == nil || len(edit.Changes[pluginURI]) == 0 {
		t.Fatalf("rename = %v, want the class renamed", edit)
	}
	if _, ok := edit.Changes[diURI]; ok {
		t.Errorf("rename edited di.xml: %v", edit.Changes[diURI])
	}
}

func rangeOf(t *testing.T, src, anchor string, offset, length int) protocol.Range {
	start := positionOf(t, src, anchor, offset)
	return protocol.Range{Start: start, End: protocol.Position{Line: start.Line, Character: start.Character + length}}
}
