package completion

import (
	"strings"
	"testing"

	frameworkwordpress "github.com/Tusk-PHP/lsp/internal/framework/wordpress"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestWordPressAssetHandleCompletion(t *testing.T) {
	assets := frameworkwordpress.NewAssets()
	assets.IndexFile("file:///site/register.php", "<?php\nwp_register_script('shop-cart', 'a.js');\nwp_register_script('shop-checkout', 'b.js');\nwp_register_script('utils', 'c.js');\nwp_register_style('shop-look', 'd.css');\n", nil)
	p := NewProvider(symbols.NewIndex(), nil, "wordpress")
	complete := func(code string) string {
		i := strings.Index(code, "|")
		pos := protocol.Position{Line: 1, Character: i}
		var out []string
		for _, it := range p.GetCompletions("file:///site/use.php", "<?php\n"+code[:i]+code[i+1:], pos) {
			if it.Kind != protocol.CompletionItemKindValue {
				continue
			}
			want := protocol.Range{Start: protocol.Position{Line: 1, Character: strings.LastIndexByte(code[:i], '\'') + 1}, End: pos}
			if it.TextEdit == nil || it.TextEdit.NewText != it.Label || it.TextEdit.Range != want {
				t.Errorf("%s: %s edits %+v", code, it.Label, it.TextEdit)
			}
			out = append(out, it.Label+":"+it.Detail)
		}
		return strings.Join(out, " ")
	}
	if got := complete(`wp_enqueue_script('sh|');`); got != "" {
		t.Errorf("without assets: %q", got)
	}
	p.SetWordPressAssets(assets)
	for code, want := range map[string]string{
		`wp_enqueue_script('shop-c|art');`:                "shop-cart:script shop-checkout:script",
		`wp_enqueue_script('shop-c|`:                      "shop-cart:script shop-checkout:script",
		`wp_enqueue_style('|');`:                          "shop-look:style",
		`wp_register_script('new', 'x.js', ['a', 'u|']);`: "utils:script",
		`strlen('sh|');`:                                  "",
	} {
		if got := complete(code); got != want {
			t.Errorf("%s offered\n%q, want\n%q", code, got, want)
		}
	}
}
