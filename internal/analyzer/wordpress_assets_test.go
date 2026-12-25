package analyzer

import (
	"testing"

	frameworkwordpress "github.com/Tusk-PHP/lsp/internal/framework/wordpress"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestDefinitionOfAWordPressAssetHandle(t *testing.T) {
	assets := frameworkwordpress.NewAssets()
	assets.IndexFile("file:///register.php", "<?php\nwp_register_script('cart', 'a.js');\n", nil)
	a := NewAnalyzer(symbols.NewIndex(), nil)
	for _, withAssets := range []bool{false, true} {
		if withAssets {
			a.SetWordPressAssets(assets)
		}
		for _, c := range []struct{ source, needle, want string }{
			{"<?php\nwp_enqueue_script('cart');\n", "cart", "register.php:1:20"},
			{"<?php\nwp_register_script('x', 'x.js', array('cart'));\n", "cart", "register.php:1:20"},
			{"<?php\nwp_enqueue_script('none');\n", "none", ""},
			{"<?php\nwp_enqueue_style('cart');\n", "cart", ""},
			{"<?php\nwp_enqueue_script($cart);\n", "cart", ""},
		} {
			got, want := "", c.want
			if !withAssets {
				want = ""
			}
			if loc := a.FindDefinition("file:///use.php", c.source, positionOf(t, c.source, c.needle)); loc != nil {
				got = places(loc.URI, loc.Range)[0]
			}
			if got != want {
				t.Errorf("%q (assets: %v): got %q, want %q", c.source, withAssets, got, want)
			}
		}
	}
}
