package magento

import (
	"path/filepath"
	"reflect"
	"testing"
)

// Layout XML binds templates to the blocks that render them in every form
// Magento reads: a <block>'s template attribute, with or without its module;
// a <referenceBlock> that changes another file's block; setTemplate and a
// template argument; and a block that names no class.
func TestLayoutsBindTemplatesToBlocks(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"vendor/shop/module-catalog/etc/module.xml": `<config><module name="Shop_Catalog"/></config>`,
		"app/code/Acme/Extra/etc/module.xml":        `<config><module name="Acme_Extra" setup_version="1"/></config>`,
		"vendor/shop/module-catalog/view/frontend/layout/catalog_product_view.xml": `<page><body>
			<referenceContainer name="content">
				<block class="Shop\Catalog\Block\Product\View" name="product.info" template="Shop_Catalog::product/view.phtml">
					<block class="\Shop\Catalog\Block\Product\View\Gallery" name="product.gallery" template="product/gallery.phtml"/>
					<block class="Shop\Catalog\Block\Product\View\Details" name="product.details">
						<action method="setTemplate">
							<argument name="template" xsi:type="string">Shop_Catalog::product/details.phtml</argument>
						</action>
					</block>
					<block class="Shop\Catalog\Block\Product\View\Tabs" name="product.tabs">
						<arguments>
							<argument name="template" xsi:type="string">Shop_Catalog::product/tabs.phtml</argument>
							<argument name="renderers" xsi:type="array">
								<item name="template" xsi:type="string">Shop_Catalog::not/a/block.phtml</item>
							</argument>
						</arguments>
					</block>
				</block>
				<block name="product.note" template="Shop_Catalog::product/note.phtml"/>
				<block class="Shop\Catalog\Block\Product\View" name="product.mailto" template="Shop_Catalog::product/view/mailto.phtml"/>
			</referenceContainer>
		</body></page>`,
		// Another module changes the gallery's template.
		"app/code/Acme/Extra/view/frontend/layout/catalog_product_view.xml": `<page><body>
			<referenceBlock name="product.gallery" template="Acme_Extra::gallery.phtml"/>
			<referenceBlock name="product.details">
				<action method="setTemplate">
					<argument name="template" xsi:type="string">Acme_Extra::details.phtml</argument>
				</action>
			</referenceBlock>
			<referenceBlock name="missing.block" template="Acme_Extra::orphan.phtml"/>
		</body></page>`,
		"vendor/shop/module-catalog/view/adminhtml/layout/catalog_product_edit.xml": `<page><body>
			<block class="Shop\Catalog\Block\Adminhtml\Edit" name="admin.edit" template="Shop_Catalog::product/view.phtml"/>
		</body></page>`,
		"vendor/shop/module-catalog/view/base/layout/default.xml": `<page><body>
			<block class="Shop\Catalog\Block\Price" name="price" template="Shop_Catalog::price.phtml"/>
		</body></page>`,
	})
	l := LoadLayouts(root)
	tpl := func(rel string) string { return filepath.Join(root, filepath.FromSlash(rel)) }
	cases := []struct {
		path string
		want []string
	}{
		// The adminhtml block renders a template of the same id, but in another area.
		{"vendor/shop/module-catalog/view/frontend/templates/product/view.phtml", []string{`Shop\Catalog\Block\Product\View`}},
		{"vendor/shop/module-catalog/view/adminhtml/templates/product/view.phtml", []string{`Shop\Catalog\Block\Adminhtml\Edit`}},
		{"vendor/shop/module-catalog/view/frontend/templates/product/gallery.phtml", []string{`Shop\Catalog\Block\Product\View\Gallery`}},
		{"vendor/shop/module-catalog/view/frontend/templates/product/view/mailto.phtml", []string{`Shop\Catalog\Block\Product\View`}},
		{"vendor/shop/module-catalog/view/frontend/templates/product/details.phtml", []string{`Shop\Catalog\Block\Product\View\Details`}},
		{"vendor/shop/module-catalog/view/frontend/templates/product/tabs.phtml", []string{`Shop\Catalog\Block\Product\View\Tabs`}},
		{"vendor/shop/module-catalog/view/frontend/templates/product/note.phtml", []string{defaultBlockClass}},
		{"app/code/Acme/Extra/view/frontend/templates/gallery.phtml", []string{`Shop\Catalog\Block\Product\View\Gallery`}},
		{"app/code/Acme/Extra/view/frontend/templates/details.phtml", []string{`Shop\Catalog\Block\Product\View\Details`}},
		// The base area's layout reaches a template of any area.
		{"vendor/shop/module-catalog/view/frontend/templates/price.phtml", []string{`Shop\Catalog\Block\Price`}},
		// A theme's override of a template has the template's blocks.
		{"app/design/frontend/Acme/theme/Shop_Catalog/templates/product/view.phtml", []string{`Shop\Catalog\Block\Product\View`}},
		{"vendor/acme/theme-frontend-x/Shop_Catalog/templates/product/view.phtml", []string{`Shop\Catalog\Block\Product\View`, `Shop\Catalog\Block\Adminhtml\Edit`}},
		{"app/code/Acme/Extra/view/frontend/templates/orphan.phtml", nil},
		{"vendor/shop/module-catalog/view/frontend/templates/not/a/block.phtml", nil},
		{"vendor/shop/module-catalog/view/frontend/templates/unused.phtml", nil},
		{"vendor/unknown/module-x/view/frontend/templates/product/view.phtml", nil},
	}
	for _, c := range cases {
		if got := l.BlockClasses(tpl(c.path)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("BlockClasses(%s) = %v, want %v", c.path, got, c.want)
		}
	}
	var none *Layouts
	if none.BlockClasses(tpl("x.phtml")) != nil {
		t.Error("nil layouts bind a template")
	}
}

// Two layouts rendering one template with different blocks give both.
func TestLayoutsUnionTheBlocksOfATemplate(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"vendor/shop/module-a/etc/module.xml":                      `<config><module name="Shop_A"/></config>`,
		"vendor/shop/module-a/view/frontend/layout/one.xml":        `<page><block class="Shop\A\Block\One" template="Shop_A::list.phtml"/></page>`,
		"vendor/shop/module-a/view/frontend/layout/two.xml":        `<page><block class="Shop\A\Block\Two" template="Shop_A::list.phtml"/><block class="Shop\A\Block\One" template="Shop_A::list.phtml"/></page>`,
		"vendor/shop/module-a/view/frontend/layout/broken.xml":     `<page><block class="Shop\A\Block\Three" template="Shop_A::list.phtml"/><block`,
		"vendor/shop/module-a/view/frontend/layout/not-phtml.xml":  `<page><block class="Shop\A\Block\Four" template="Shop_A::list.html"/></page>`,
		"vendor/shop/module-a/view/frontend/templates/list.phtml":  `<?php $block->getItems();`,
		"vendor/shop/module-a/view/frontend/layout/unreadable.xml": "",
	})
	got := LoadLayouts(root).BlockClasses(filepath.Join(root, "vendor/shop/module-a/view/frontend/templates/list.phtml"))
	want := []string{`Shop\A\Block\Three`, `Shop\A\Block\One`, `Shop\A\Block\Two`}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("BlockClasses = %v, want %v", got, want)
	}
}

func TestIsLayoutFile(t *testing.T) {
	for path, want := range map[string]bool{
		"/m/view/frontend/layout/default.xml": true,
		"/t/Shop_A/layout/default.xml":        true,
		"/m/etc/module.xml":                   true,
		"/m/etc/di.xml":                       false,
		"/m/module.xml":                       false,
		"/m/view/frontend/layout/x.phtml":     false,
	} {
		if got := IsLayoutFile(path); got != want {
			t.Errorf("IsLayoutFile(%s) = %v", path, got)
		}
	}
}

// A virtual type is made from a class, possibly through other virtual types.
func TestDIConcreteType(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"vendor/shop/module-a/etc/di.xml": `<config>
			<virtualType name="Shop\A\Block\Special" type="Shop\A\Block\Base"/>
			<virtualType name="shopSpecialer" type="\Shop\A\Block\Special"/>
			<virtualType name="loopA" type="loopB"/>
			<virtualType name="loopB" type="loopA"/>
		</config>`,
	})
	di := LoadDI(root)
	for name, want := range map[string]string{
		`Shop\A\Block\Special`: `Shop\A\Block\Base`,
		`shopspecialer`:        `Shop\A\Block\Base`,
		`\Shop\A\Block\Base`:   `Shop\A\Block\Base`,
	} {
		if got := di.ConcreteType(name); got != want {
			t.Errorf("ConcreteType(%s) = %s, want %s", name, got, want)
		}
	}
	if got := di.ConcreteType("loopA"); got != "loopA" && got != "loopB" {
		t.Errorf("a loop of virtual types = %s", got)
	}
	var none *DIConfig
	if got := none.ConcreteType(`\X\Y`); got != `X\Y` {
		t.Errorf("nil config ConcreteType = %s", got)
	}
}
