package container

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// In a Magento project, `$block` in a template is the block layout XML
// renders it with: a virtual type as its class, a union for several, and
// nothing for a class the index doesn't have. A changed layout is read again.
func TestMagentoTemplateBlockIsTypedFromLayouts(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) string {
		t.Helper()
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write("vendor/shop/module-a/etc/module.xml", `<config><module name="Shop_A"/></config>`)
	write("vendor/shop/module-a/etc/di.xml", `<config><virtualType name="shopSpecialView" type="Shop\A\Block\View"/></config>`)
	layout := write("vendor/shop/module-a/view/frontend/layout/default.xml", `<page>
		<block class="Shop\A\Block\View" template="Shop_A::view.phtml"/>
		<block class="shopSpecialView" template="Shop_A::special.phtml"/>
		<block class="Shop\A\Block\Missing" template="Shop_A::missing.phtml"/>
	</page>`)
	tpl := func(name string) string {
		return filepath.Join(root, "vendor/shop/module-a/view/frontend/templates", name)
	}

	idx := symbols.NewIndex()
	idx.IndexFile("file:///Blocks.php", "<?php\nnamespace Shop\\A\\Block;\nclass View { function title() {} }\nclass List_ { function items() {} }\n")
	ca := NewContainerAnalyzer(idx, root, "magento")
	if err := ca.Analyze(); err != nil {
		t.Fatal(err)
	}
	e := NewEngine(idx, ca)
	if e.TemplateVar == nil {
		t.Fatal("a Magento engine has no template hook")
	}
	blockIn := func(path, src string) string {
		t.Helper()
		lines := resolve.SplitLines(src)
		file := parser.ParseFile(src, token.Latest)
		for i, l := range lines {
			if c := strings.Index(l, "$block->"); c >= 0 {
				r := e.ResolverFor(symbols.PathToURI(path), src)
				return r.ResolveVariableTypeTyped("$block", lines, textpos.Position{Line: i, Character: c + 1}, file).FullString()
			}
		}
		t.Fatal("no $block-> in the template")
		return ""
	}
	const src = "<?php\n?><h1><?= $block->title() ?></h1>\n"
	for _, c := range []struct{ name, src, want string }{
		{"view.phtml", src, `Shop\A\Block\View`},
		{"special.phtml", src, `Shop\A\Block\View`},
		{"missing.phtml", src, ""},
		{"unbound.phtml", src, ""},
		{"view.phtml", "<?php\n/** @var \\Shop\\A\\Block\\List_ $block */\n?><?= $block->items() ?>\n", `Shop\A\Block\List_`},
	} {
		if got := blockIn(tpl(c.name), c.src); got != c.want {
			t.Errorf("$block in %s = %q, want %q", c.name, got, c.want)
		}
	}
	if got := e.TemplateVar(nil, symbols.PathToURI(tpl("view.phtml")), "$other"); !got.IsEmpty() {
		t.Errorf("another variable = %q", got.FullString())
	}
	if got := e.TemplateVar(nil, symbols.PathToURI(filepath.Join(root, "view.php")), "$block"); !got.IsEmpty() {
		t.Errorf("$block in a PHP file = %q", got.FullString())
	}

	write("vendor/shop/module-a/view/frontend/layout/default.xml", `<page>
		<block class="Shop\A\Block\View" template="Shop_A::view.phtml"/>
		<block class="Shop\A\Block\List_" template="Shop_A::view.phtml"/>
	</page>`)
	if err := ca.Update(layout); err != nil {
		t.Fatal(err)
	}
	if got := blockIn(tpl("view.phtml"), src); got != `Shop\A\Block\View|Shop\A\Block\List_` {
		t.Errorf("$block after the layout changed = %q", got)
	}

	other := NewContainerAnalyzer(idx, root, "laravel")
	other.Update(layout)
	if other.MagentoLayouts() != nil {
		t.Error("a Laravel project read layout XML")
	}
	var none *ContainerAnalyzer
	if none.MagentoLayouts() != nil {
		t.Error("a nil container has layouts")
	}
}
