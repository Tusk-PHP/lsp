package completion

import (
	"fmt"
	"strings"
	"testing"

	frameworkwordpress "github.com/Tusk-PHP/lsp/internal/framework/wordpress"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestWordPressHookNameCompletion(t *testing.T) {
	hooks := frameworkwordpress.NewHooks()
	hooks.IndexFile("file:///site/wp-includes/post.php", `<?php
do_action( 'save_post', 1 );
apply_filters( 'save_title', 'x' );
do_action( 'save_both' );
apply_filters( 'save_both', 1 );
do_action_deprecated( 'save_old', array(), '1.0' );
do_action( "save_{$type}" );
add_action( 'save_never_fired', 'x' );
do_action( 'init' );
`, nil)
	p := NewProvider(symbols.NewIndex(), nil, "wordpress")
	complete := func(code string) string {
		src := "<?php\n" + code
		i := strings.Index(src, "|")
		src = src[:i] + src[i+1:]
		pos := protocol.Position{Line: 1, Character: i - len("<?php\n")}
		var out []string
		for _, it := range p.GetCompletions("file:///site/wp-content/plugins/shop/shop.php", src, pos) {
			if it.Kind != protocol.CompletionItemKindEvent {
				continue
			}
			if it.TextEdit == nil || it.TextEdit.NewText != it.Label || it.TextEdit.Range.End != pos {
				t.Errorf("%s: %s edits %+v", code, it.Label, it.TextEdit)
				continue
			}
			item := fmt.Sprintf("%s:%s:%s:%d", it.SortText, it.Label, it.Detail, it.TextEdit.Range.Start.Character)
			if it.Deprecated {
				item += ":deprecated"
			}
			out = append(out, item)
		}
		return strings.Join(out, " ")
	}
	if got := complete(`add_action('sa|');`); got != "" {
		t.Errorf("without hooks: %q", got)
	}
	p.SetWordPressHooks(hooks)
	actions := "0save_both:save_both:action:12 0save_old:save_old:action:12:deprecated 0save_post:save_post:action:12 1save_title:save_title:filter:12"
	for code, want := range map[string]string{
		`add_action('sa|ve', 'x');`:  actions,
		`add_action('sa|`:            actions,
		`add_action("sa|", 'x');`:    actions,
		`add_filter('sa|');`:         "0save_both:save_both:filter:12 0save_title:save_title:filter:12 1save_old:save_old:action:12:deprecated 1save_post:save_post:action:12",
		`do_action('in|');`:          "0init:init:action:11",
		`do_action('zzz|');`:         "",
		`add_action('init', 'sa|');`: "",
		`strlen('sa|');`:             "",
		`sa|`:                        "",
	} {
		if got := complete(code); got != want {
			t.Errorf("%s offered\n%q, want\n%q", code, got, want)
		}
	}
}
