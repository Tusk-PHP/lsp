package magento

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLoadDI(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"app/etc/di.xml": `<config><preference for="Shop\Api\CartInterface" type="Shop\Model\Cart"/></config>`,
		// A module's global preference comes after app/etc's, an area's last;
		// the same class twice is listed once.
		"vendor/shop/module-cart/etc/di.xml": `<config>
    <preference for="\Shop\Api\CartInterface" type="Shop\Model\GuestCart"/>
    <preference for="Shop\Api\CartInterface" type="Shop\Model\Cart"/>
</config>`,
		"app/code/Shop/Admin/etc/adminhtml/di.xml": `<config>
  <preference for="shop\api\cartinterface" type="Shop\Model\AdminCart"/>
  <virtualType name="shopCartPool" type="Shop\Model\Pool"/>
  <type name='Shop\Model\Cart'>
    <arguments>
      <argument name="pool" xsi:type="object">shopCartPool</argument>
      <argument name="items" xsi:type="array">
        <item name="first" xsi:type="object">
            Shop\Model\Item
        </item>
        <item name="label" xsi:type="string">Shop\Not\A\Class</item>
      </argument>
    </arguments>
  </type>
</config>`,
		// Read up to the error.
		"app/code/Shop/Broken/etc/di.xml":    `<config><type name="Shop\Model\Broken"/><type name="`,
		"app/code/Shop/Broken/etc/other.xml": `<config><type name="Shop\Model\Other"/></config>`,
		// Half a preference names a class but prefers nothing.
		"app/code/Shop/Half/etc/di.xml": `<config><preference for="Shop\Api\HalfInterface"/></config>`,
	})
	// A folder named di.xml can't be read.
	if err := os.MkdirAll(filepath.Join(root, "vendor", "shop", "module-dir", "etc", "di.xml"), 0o755); err != nil {
		t.Fatal(err)
	}
	c := LoadDI(root)

	want := []string{`Shop\Model\Cart`, `Shop\Model\GuestCart`, `Shop\Model\AdminCart`}
	if got := c.Preferences(`\Shop\Api\CartInterface`); !reflect.DeepEqual(got, want) {
		t.Errorf("preferences = %v, want %v", got, want)
	}
	if got := c.Preferences(`Shop\Api\HalfInterface`); got != nil {
		t.Errorf("preferences of half a <preference> = %v", got)
	}
	if got := c.Preferences(`Shop\Model\Cart`); got != nil {
		t.Errorf("preferences of a class with none = %v", got)
	}

	for class, count := range map[string]int{
		`Shop\Api\CartInterface`: 4,
		`Shop\Model\Cart`:        3, // two preferences and a <type>
		`Shop\Model\Pool`:        1,
		`Shop\Model\Item`:        1,
		`Shop\Model\Broken`:      1,
		`Shop\Model\Other`:       0, // not a di.xml
		`Shop\Not\A\Class`:       0, // a string argument
		`shopCartPool`:           0, // a virtual type's name
		`Shop\Api\HalfInterface`: 1,
	} {
		if got := len(c.Mentions(class)); got != count {
			t.Errorf("%s: %d mentions, want %d", class, got, count)
		}
	}

	item := c.Mentions(`Shop\Model\Item`)[0]
	if !strings.HasSuffix(item.Path, filepath.FromSlash("adminhtml/di.xml")) || item.Line != 8 || item.Col != 12 || item.Len != len(`Shop\Model\Item`) {
		t.Errorf("item mention = %+v, want line 8, column 12 of adminhtml/di.xml", item)
	}
	// Files are read in path order: adminhtml/di.xml's <type> comes first.
	if first := c.Mentions(`Shop\Model\Cart`)[0]; first.Line != 3 || first.Col != 14 {
		t.Errorf("<type name='…'> mention = %+v, want line 3, column 14", first)
	}

	var none *DIConfig
	if none.Preferences(`Shop\Api\CartInterface`) != nil || none.Mentions(`Shop\Model\Cart`) != nil {
		t.Error("a nil config answered")
	}
}

func TestIsDIFile(t *testing.T) {
	for path, want := range map[string]bool{
		"/m/etc/di.xml":          true,
		"/m/etc/frontend/di.xml": true,
		"/m/etc/config.xml":      false,
		"/m/di.xml":              false,
		"/m/etc/a/b/di.xml":      false,
	} {
		if got := IsDIFile(filepath.FromSlash(path)); got != want {
			t.Errorf("IsDIFile(%s) = %v, want %v", path, got, want)
		}
	}
}

func TestClassName(t *testing.T) {
	for value, want := range map[string]string{
		`Shop\Model\Cart`:    `Shop\Model\Cart`,
		` \Shop\Model\Cart `: `Shop\Model\Cart`,
		`shopCartPool`:       "",
		`Shop\1Bad`:          "",
		`Shop\\Double`:       "",
		`Shop\Model\Cart9`:   `Shop\Model\Cart9`,
	} {
		if got := className(value); got != want {
			t.Errorf("className(%q) = %q, want %q", value, got, want)
		}
	}
}
