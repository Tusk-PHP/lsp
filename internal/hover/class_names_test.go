package hover

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestHoverOnAClassLooksWherePHPDoes(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///other.php", "<?php\nnamespace Other;\nclass Box { static function make() {} }\nfunction go() {}\n")
	p := NewProvider(idx, nil, "none")
	for marked, want := range map[string]string{
		"<?php\nnamespace App;\nnew B|ox();":                             "",
		"<?php\nnamespace App;\nB|ox::make();":                           "",
		"<?php\nnamespace App;\nBox::m|ake();":                           "",
		"<?php\nnamespace App;\nuse function Nope\\g|o;":                 "",
		"<?php\nnamespace App;\nuse function Other\\g|o;":                `**Other\go**`,
		"<?php\nnamespace App;\nuse Other\\Box;\nnew B|ox();":            `**Other\Box**`,
		"<?php\nnamespace App;\nuse Other\\Box;\nBox::m|ake();":          `**Other\Box::make**`,
		"<?php\nnamespace App;\n// see B|ox":                             `**Other\Box**`,
		"<?php\nnamespace App;\n/** @var B|ox $b */\n$b = 1;":            "",
		"<?php\nnamespace App;\nuse Other\\Box;\n/** @var B|ox $b */\n;": `**Other\Box**`,
	} {
		before, after, _ := strings.Cut(marked, "|")
		pos := protocol.Position{Line: strings.Count(before, "\n"), Character: len(before) - strings.LastIndexByte(before, '\n') - 1}
		got := ""
		if h := p.GetHover("file:///use.php", before+after, pos); h != nil {
			got, _, _ = strings.Cut(h.Contents.Value, "\n")
		}
		if got != want {
			t.Errorf("%q: hover = %q, want %q", marked, got, want)
		}
	}
}
