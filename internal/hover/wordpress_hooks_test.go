package hover

import (
	"strings"
	"testing"

	frameworkwordpress "github.com/Tusk-PHP/lsp/internal/framework/wordpress"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestWordPressHookHover(t *testing.T) {
	const core, plugin = "file:///site/wp-includes/post.php", "file:///site/wp-content/plugins/shop/shop.php"
	coreSrc := `<?php
/**
 * Fires once a post has been saved.
 *
 * @param int     $post_id Post ID.
 * @param WP_Post $post    Post object.
 */
do_action( 'save_post', $post_id, $post );
do_action( 'undocumented', $post );
do_action( "save_post_{$type}", $post_id );
`
	src := `<?php
add_action( 'save_post', 'shop_save' );
add_filter( 'undocumented', 'shop_save' );
add_action( 'never_fired', 'shop_save' );
add_action( "save_post_{$x}", 'shop_save' );
add_action( 'save_post_', 'shop_save' );
echo 'save_post is text';
`
	idx := symbols.NewIndex()
	idx.IndexFile(core, coreSrc)
	idx.IndexFile(plugin, src)
	p := NewProvider(idx, nil, "wordpress")
	if got := drupalHoverAt(t, p, plugin, src, "ave_post'"); got != "" {
		t.Errorf("without hooks: %q", got)
	}
	hooks := frameworkwordpress.NewHooks()
	hooks.IndexFile(core, coreSrc, nil)
	hooks.IndexFile(plugin, src, nil)
	p.SetWordPressHooks(hooks)

	got := drupalHoverAt(t, p, plugin, src, "ave_post'")
	for _, want := range []string{"do_action( 'save_post', $post_id, $post )", "Fires once a post has been saved.", "`$post`", "`WP_Post`", "Post object."} {
		if !strings.Contains(got, want) {
			t.Errorf("hover on save_post = %q, want %q in it", got, want)
		}
	}
	if got := drupalHoverAt(t, p, plugin, src, "ndocumented'"); got != "```php\ndo_action( 'undocumented', $post )\n```\n" {
		t.Errorf("hover on an undocumented hook = %q", got)
	}
	for _, at := range []string{"ever_fired", "ave_post_{", "ave_post_'", "ave_post is"} {
		if got := drupalHoverAt(t, p, plugin, src, at); got != "" {
			t.Errorf("hover at %q = %q, want none", at, got)
		}
	}

	// The file that fires it changed and hasn't been read again.
	idx.IndexFile(core, "<?php\n")
	if got := drupalHoverAt(t, p, plugin, src, "ave_post'"); got != "" {
		t.Errorf("hover from another text = %q", got)
	}
}
