package wordpress

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Tusk-PHP/parser/ast"
	phpparser "github.com/Tusk-PHP/parser/parser"
	"github.com/Tusk-PHP/parser/token"
)

// registered lists the handles code registers, each with the text its place
// in the code covers.
func registered(t *testing.T, uri, code string) (scripts, styles string) {
	t.Helper()
	src := "<?php\n" + code
	a := NewAssets()
	found := a.IndexFile(uri, src, nil)
	lines := strings.Split(src, "\n")
	list := func(kind AssetKind) string {
		var out []string
		for _, name := range a.StartingWith(AssetArg{Kind: kind}) {
			asset, ok := a.Find("", AssetArg{Kind: kind, Handle: name})
			if !ok || asset.URI != uri {
				t.Errorf("%s: %s is offered but not found: %+v", code, name, asset)
				continue
			}
			at := lines[asset.Range.Start.Line][asset.Range.Start.Character:asset.Range.End.Character]
			if at == name {
				out = append(out, name)
			} else {
				out = append(out, fmt.Sprintf("%s@%s", name, at))
			}
		}
		return strings.Join(out, " ")
	}
	scripts, styles = list(Script), list(Style)
	if found != (scripts+styles != "") {
		t.Errorf("%s: IndexFile says %v", code, found)
	}
	return scripts, styles
}

func TestAssetsReadTheHandlesAFileRegisters(t *testing.T) {
	const file = "file:///site/wp-content/plugins/shop/shop.php"
	for _, c := range []struct{ code, scripts, styles string }{
		{`wp_register_script('cart', 'cart.js');`, "cart", ""},
		{`wp_register_style("cart", 'cart.css');`, "", "cart"},
		{`\WP_Register_Script(src: 'cart.js', handle: 'cart');`, "cart", ""},
		{`wp_register_script('car\'t', 'x.js');`, `car't@'car\'t'`, ""},
		{`wp_register_script('cart');`, "cart", ""},
		// Enqueueing a script with its source registers it too.
		{`wp_enqueue_script('cart', $src); wp_enqueue_style('look', 'x.css');`, "cart", "look"},
		{`wp_enqueue_script('cart'); wp_enqueue_script('b', ''); wp_enqueue_script('c', false); wp_localize_script('d', 'e', []);`, "", ""},
		{`$scripts->add('utils', 'u.js'); $wp_styles->add('common', 'c.css'); wp_scripts()->add('late', 'l.js'); wp_styles()->add('look', 'l.css');`, "late utils", "common look"},
		{`$cart->add('utils', 'u.js'); cart()->add('late', 'l.js'); $scripts->remove('utils');`, "", ""},
		{`wp_register_script('', 'x.js'); wp_register_script($handle, 'x.js'); wp_register_script(...$args); wp_register_script();`, "", ""},
		{`wp_register_script(name() . 'x', 'x.js'); wp_register_script("a{$b}", 'x.js'); wp_register_script(strtolower('X'), 'x.js');`, "", ""},
		// A handle held in a variable, or put together.
		{`function f() { $h = 'cart'; wp_register_script($h, 'x.js'); } function g() { $h = 'other'; }`, "cart", ""},
		{`$h = 'cart'; $h .= '-x'; function f() { wp_register_script($h, 'x.js'); }`, "", ""},
		{`$h = 'a'; wp_register_script($h, 'x.js'); $h = 'b'; wp_register_style($h, 'x.css'); wp_register_script($h ?? 'c', 'x.js');`, "a", "b"},
		{`wp_register_script('shop-' . 'cart', 'x.js');`, "shop-cart@'shop-' . 'cart'", ""},
		{`$h = 'cart'; wp_register_script('shop-' . $h, 'x.js'); wp_register_script("$h-x", 'x.js');`, "cart-x@cart shop-cart@cart", ""},
		// A loop over a list of them.
		{`foreach (['a' => 'a.js', 'b' => 'b.js'] as $h => $src) { wp_register_script($h, $src); }`, "a b", ""},
		{`$all = array('a' => array(), 'b' => array(), 3 => 1, 'c'); foreach ($all as $h => $deps) { $scripts->add($h, 'x', $deps); }`, "a b", ""},
		{`foreach (array('all', 'html5') as $h) { $scripts->add("plupload-$h", false); }`, "plupload-all@all plupload-html5@html5", ""},
		{`foreach (['theme' => []] as $package => $deps) { $handle = 'wp-' . $package; $styles->add($handle, 'x'); }`, "", "wp-theme@theme"},
		{`$all = ['a' => 1]; $all = apply_filters('all', $all); foreach ($all as $h => $x) { wp_register_script($h, 'x'); } wp_register_style($h, 'x');`, "a", ""},
		{`foreach ($rows as $h => $src) { wp_register_script($h, $src); } foreach (rows() as $h) { wp_register_script($h, 'x'); }`, "", ""},
		// A list of what each is registered with.
		{`$all = [['handle' => 'a', 'src' => 'a.js'], ['src' => 'x'], 'c', ['handle' => 'b']]; foreach ($all as $one) { wp_register_script($one['handle'], $one['src']); wp_register_style("$one[handle]-css", 'x'); }`, "a b", "a-css@a b-css@b"},
		{`foreach ($all as $one) { wp_register_script($one[$h], 'x'); wp_register_script($one['a']['b'], 'x'); wp_register_script($one[], 'x'); } wp_register_script($two['handle'], 'x');`, "", ""},
		// A method or function of the file that registers what it's given.
		{`class A {
			static function scripts() { $scripts = ['wc-cart' => ['src' => 'c.js'], 'wc-checkout' => []]; return $scripts; }
			static function register($name, $path = '') { wp_register_script($name, $path); }
			function all() {
				foreach (self::scripts() as $name => $props) { self::register($name, $props['src']); }
				$this->register('extra');
				static::register(path: 'x.js', name: 'named');
				$other->register('not-ours');
				Other::register('nor-this');
			}
		}`, "extra named wc-cart wc-checkout", ""},
		{`function reg($h) { wp_register_style($h, 'x'); } function all() { return apply_filters('all', ['a' => 1]); } reg('b'); foreach (all() as $h => $x) { reg($h); }`, "", "a b"},
		{`class A { function list() { return ['a' => 1]; } function go() { foreach ($this->list() as $h => $x) { wp_register_script($h, 'x'); } foreach ($that->list() as $h => $x) { wp_register_style($h, 'x'); } } }`, "a", ""},
		{`add_action('init', function ($h) { wp_register_script($h, 'x'); wp_register_script('a', 'x'); });`, "a", ""},
		{`foreach ([[1 => 'x', , 'handle' => 'a'], 5] as $one) { wp_register_script($one['handle'], 'x'); wp_register_style(5, 'x'); }`, "a", ""},
		// Code being typed.
		{`$f = wp_register_script(...); $g = $this->add(...); $h = self::add(...); wp_register_script('a', 'x'); class A { function ($h) { wp_register_script($h, 'x'); } }`, "a", ""},
		// Nothing here ends.
		{`function reg($h) { reg($h . 'x'); reg('y' . $h); wp_register_script($h, 'x'); } $a = $a . $a; wp_register_script($a, 'x'); function l() { return l(); } foreach (l() as $h) { wp_register_script($h, 'x'); }`, "", ""},
	} {
		scripts, styles := registered(t, file, c.code)
		if scripts != c.scripts || styles != c.styles {
			t.Errorf("%s: scripts %q and styles %q, want %q and %q", c.code, scripts, styles, c.scripts, c.styles)
		}
	}
}

// Whatever a file puts together, reading it ends soon and stays small.
func TestAssetsGiveUpOnAFileThatAsksForTooMuch(t *testing.T) {
	list := func(n int) string { return "['" + strings.Repeat("a','", n) + "']" }
	doubled := "$a = '" + strings.Repeat("a", 150) + "'; $a = $a . $a; wp_register_script($a, 'x');"
	for name, code := range map[string]string{
		"many handles":         "foreach (" + list(60) + " as $h) { wp_register_script($h . $h . $h . $h, 'x'); }",
		"a long string":        "wp_register_script('" + strings.Repeat("a", 1<<20) + "', 'x');",
		"a string that grows":  doubled,
		"a long list":          "foreach (" + list(maxAssetSteps) + " as $h) { wp_register_script($h, 'x'); }",
		"a list of long rows":  "foreach ([" + list(maxAssetSteps) + "] as $h) { wp_register_script($h['a'], 'x'); }",
		"many lists":           "$l = " + list(maxAssetSteps/2) + "; $m = $l; foreach ($m as $h) { wp_register_script($h, 'x'); }",
		"many assignments":     strings.Repeat("$h = 1;\n", maxAssetSteps) + "wp_register_script($h, 'x');",
		"many calls":           "function reg($h) { wp_register_script($h, 'x'); }" + strings.Repeat("reg('a');\n", maxAssetSteps),
		"many loops":           strings.Repeat("foreach ([] as $h) {}\n", maxAssetSteps) + "wp_register_script($h, 'x');",
		"many functions' ends": "function f() {" + strings.Repeat("return 1;\n", maxAssetSteps) + "} foreach (f() as $h) { wp_register_script($h, 'x'); }",
	} {
		if NewAssets().IndexFile("file:///big.php", "<?php\n"+code, nil) {
			t.Errorf("%s: handles were read", name)
		}
	}
	if scripts, _ := registered(t, "file:///big.php", "wp_register_script('"+strings.Repeat("a", maxHandleLength)+"', 'x');"); len(scripts) != maxHandleLength {
		t.Errorf("the longest handle: %q", scripts)
	}
}

// WordPress keeps the list of its packages, such as wp-blocks, in a file of
// its own.
func TestAssetsReadWordPressPackages(t *testing.T) {
	const code = `return array('a11y.js' => array('dependencies' => array('wp-i18n')), 'blocks.min.js' => array(), $x => 1);`
	if scripts, _ := registered(t, "file:///site/wp-includes/assets/script-loader-packages.php", code); scripts != "wp-a11y@a11y wp-blocks@blocks" {
		t.Errorf("core's packages: %q", scripts)
	}
	if scripts, _ := registered(t, "file:///site/assets/script-loader-packages.php", code); scripts != "" {
		t.Errorf("another file's: %q", scripts)
	}
}

func TestAssetsHandleArg(t *testing.T) {
	a := NewAssets()
	for code, want := range map[string]string{
		`wp_enqueue_script('ca|rt');`:                           "script ca cart",
		`WP_Enqueue_Style('ca|rt', 'x.css');`:                   "style ca cart",
		`wp_localize_script(handle: 'ca|rt');`:                  "script ca cart",
		`wp_add_inline_style('ca|rt', '');`:                     "style ca cart",
		`wp_script_is('ca|rt');`:                                "script ca cart",
		`wp_enqueue_script('a', 'x.js', ['ca|rt']);`:            "script ca cart",
		`wp_register_style('a', 'x.css', array('b', 'ca|rt'));`: "style ca cart",
		`wp_register_script('a', 'x.js', deps: ['ca|rt']);`:     "script ca cart",
		`$scripts->add('a', 'x.js', array('ca|rt'));`:           "script ca cart",
		`wp_styles()->add('a', 'x.css', array('ca|rt'));`:       "style ca cart",
		`wp_register_script('ca|rt', 'x.js');`:                  "", // it names a new one
		`$scripts->add('ca|rt', 'x.js');`:                       "",
		`$cart->add('a', 'x.js', array('ca|rt'));`:              "",
		`wp_enqueue_script('a', 'ca|rt');`:                      "",
		`wp_enqueue_script(['ca|rt']);`:                         "",
		`wp_enqueue_script('a', 'x.js', 'ca|rt');`:              "",
		`wp_localize_script('a', 'x', ['ca|rt']);`:              "",
		`wp_enqueue_script($ca|rt);`:                            "",
		`strlen('ca|rt');`:                                      "",
	} {
		at := strings.Index(code, "|")
		src := "<?php\n" + code[:at] + code[at+1:]
		arg, _ := ast.CallArgAt(phpparser.Parse(src, token.Latest), src, uint32(at+len("<?php\n")))
		got := ""
		if handle, ok := a.HandleArg(arg); ok {
			got = fmt.Sprintf("%s %s %s", handle.Kind, handle.Partial, handle.Handle)
		}
		if got != want {
			t.Errorf("%s: got %q, want %q", code, got, want)
		}
	}
	if _, ok := (*Assets)(nil).HandleArg(ast.CallArg{}); ok {
		t.Error("a project that isn't WordPress has handles")
	}
}

// The call that registers a handle is found before one that also enqueues it,
// then the file's own before another's.
func TestAssetsFindTheRegistrationThatCounts(t *testing.T) {
	a := NewAssets()
	a.IndexFile("file:///a.php", "<?php\nwp_enqueue_script('cart', 'a.js');\n", nil)
	a.IndexFile("file:///b.php", "<?php\nwp_register_script('cart', 'b.js');\n", nil)
	a.IndexFile("file:///c.php", "<?php\n\nwp_register_script('cart', 'c.js');\n", nil)
	arg := AssetArg{Kind: Script, Handle: "cart"}
	for from, want := range map[string]string{"file:///a.php": "file:///b.php", "file:///c.php": "file:///c.php", "file:///d.php": "file:///b.php"} {
		if got, _ := a.Find(from, arg); got.URI != want {
			t.Errorf("from %s: got %s, want %s", from, got.URI, want)
		}
	}
	a.IndexFile("file:///b.php", "", nil)
	a.IndexFile("file:///c.php", "<?php\nwp_register_script('basket', 'c.js');\n", nil)
	if got, _ := a.Find("", arg); got.URI != "file:///a.php" {
		t.Errorf("after the edits: %s", got.URI)
	}
	if got := strings.Join(a.StartingWith(AssetArg{Kind: Script, Partial: "b"}), " "); got != "basket" {
		t.Errorf("starting with b: %q", got)
	}
	a.IndexFile("file:///a.php", "", nil)
	if got := a.StartingWith(AssetArg{Kind: Script}); len(got) != 1 {
		t.Errorf("after removing the last file that registers cart: %q", got)
	}
	if _, ok := a.Find("", AssetArg{Kind: Style, Handle: "cart"}); ok {
		t.Error("a script's handle is found as a style's")
	}
	if (*Assets)(nil).IndexFile("file:///a.php", "<?php", nil) {
		t.Error("a project that isn't WordPress has assets")
	}
}
