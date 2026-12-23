package analyzer

import (
	"fmt"
	"strings"
	"testing"

	frameworkwordpress "github.com/Tusk-PHP/lsp/internal/framework/wordpress"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestWordPressHookNavigation(t *testing.T) {
	const core, plugin = "file:///site/wp-includes/post.php", "file:///site/wp-content/plugins/shop/shop.php"
	coreSrc := `<?php
/** This action is documented in wp-includes/post.php */
do_action( 'save_post', 1 );
/** Fires once a post has been saved. */
do_action( 'save_post', 1 );
do_action( "save_post_{$type}", 1 );
`
	src := `<?php
function shop_save() {}
add_action( 'save_post', 'shop_save' );
remove_action( 'save_post', 'shop_save' );
add_action( 'never_fired', 'shop_save' );
add_action( "save_post_{$x}", 'shop_save' );
add_action( 'save_post_page', 'shop_save' );
shop_save( 'save_post' );
`
	idx := symbols.NewIndex()
	hooks := frameworkwordpress.NewHooks()
	for uri, text := range map[string]string{core: coreSrc, plugin: src} {
		idx.IndexFile(uri, text)
		hooks.IndexFile(uri, text, nil)
	}
	a := NewAnalyzer(idx, nil)
	at := func(marker string) protocol.Position {
		i := strings.Index(src, marker)
		if i < 0 {
			t.Fatalf("no %q", marker)
		}
		return protocol.Position{Line: strings.Count(src[:i], "\n"), Character: i - strings.LastIndex(src[:i], "\n") - 1}
	}
	place := func(l protocol.Location) string {
		return fmt.Sprintf("%s:%d:%d-%d", l.URI[strings.LastIndex(l.URI, "/")+1:], l.Range.Start.Line+1, l.Range.Start.Character, l.Range.End.Character)
	}
	definition := func(marker string) string {
		if l := a.FindDefinition(plugin, src, at(marker)); l != nil {
			return place(*l)
		}
		return ""
	}
	references := func(marker string) string {
		var out []string
		for _, l := range a.FindReferences(plugin, src, at(marker)) {
			out = append(out, place(l))
		}
		return strings.Join(out, " ")
	}
	if d, r := definition("ave_post'"), references("ave_post'"); d != "" || r != "" {
		t.Errorf("without hooks: definition %q, references %q", d, r)
	}

	a.SetWordPressHooks(hooks)
	for _, c := range []struct{ at, definition, references string }{
		{"ave_post'", "post.php:5:12-21", "shop.php:3:13-22 shop.php:4:16-25 post.php:3:12-21 post.php:5:12-21"},
		{"ever_fired", "", "shop.php:5:13-24"},
		{"ave_post_{", "", ""},
		{"ave_post_page", "", "shop.php:7:13-27"},
		{"ave_post' );", "", ""}, // another function's argument is only text
		{"hop_save() {}", "shop.php:2:9-18", "shop.php:2:9-18 shop.php:8:0-9"},
	} {
		if d := definition(c.at); d != c.definition {
			t.Errorf("definition at %q = %q, want %q", c.at, d, c.definition)
		}
		if r := references(c.at); r != c.references {
			t.Errorf("references at %q = %q, want %q", c.at, r, c.references)
		}
	}
}
