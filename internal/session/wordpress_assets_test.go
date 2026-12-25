package session

import (
	"slices"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
)

// The handles a workspace reads are the ones completion and definition use, in
// a WordPress project only.
func TestWordPressAssetsAreWiredTogether(t *testing.T) {
	const registers, plugin = "file:///shop/register.php", "file:///shop/shop.php"
	const src = "<?php\nwp_enqueue_script( 'shop-cart' );\n"
	for _, framework := range []string{"wordpress", "laravel"} {
		s := wordpressSession(t, framework)
		s.ws.IndexFile(registers, "<?php\nwp_register_script( 'shop-cart', 'cart.js' );\n")
		s.ws.IndexFile(plugin, src)
		known := framework == "wordpress"
		loc := s.Analyzer().FindDefinition(plugin, src, position(t, src, "shop-cart", false))
		if got := loc != nil && loc.URI == registers; got != known {
			t.Errorf("%s: definition = %+v", framework, loc)
		}
		items := s.Completion().GetCompletions(plugin, src, position(t, src, "'shop", true))
		if got := slices.ContainsFunc(items, func(it protocol.CompletionItem) bool { return it.Label == "shop-cart" }); got != known {
			t.Errorf("%s: completion = %+v", framework, items)
		}
	}
}
