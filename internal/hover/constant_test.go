package hover

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/container"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestHoverOnAConstantLooksWherePHPDoes(t *testing.T) {
	idx := symbols.NewIndex()
	idx.RegisterBuiltins()
	idx.IndexFile("file:///foo.php", "<?php\nnamespace Foo;\n/** Only in Foo. */\nconst BARX = 1;\n")
	idx.IndexFile("file:///global.php", "<?php\ndefine('APP_VERSION', '1.2');\n")
	p := NewProvider(idx, container.NewContainerAnalyzer(idx, "/tmp", "none"), "none")
	src := `<?php
echo BARX;
namespace Other;
echo BARX;
echo \Foo\BARX;
echo APP_VERSION;
class Own { const BARX = 2; function f() { return BARX + self::BARX; } }
namespace Foo;
echo BARX;
echo barx;
`
	idx.IndexFile("file:///use.php", src)
	for _, c := range []struct {
		line   int
		needle string
		want   string
	}{
		{1, "BARX", ""},
		{3, "BARX", ""},
		{4, "BARX", `**Foo\BARX**`},
		{5, "APP_VERSION", "**APP_VERSION**"},
		{6, "BARX = 2", `**Other\Own::BARX**`},
		{6, "BARX + ", ""},
		{6, "BARX; }", `**Other\Own::BARX**`},
		{8, "BARX", `**Foo\BARX**`},
		{9, "barx", ""},
	} {
		at := strings.Index(strings.Split(src, "\n")[c.line], c.needle)
		h := p.GetHover("file:///use.php", src, protocol.Position{Line: c.line, Character: at + 1})
		switch {
		case c.want == "" && h != nil:
			t.Errorf("line %d, %q: hover = %q, want none", c.line, c.needle, h.Contents.Value)
		case c.want != "" && (h == nil || !strings.HasPrefix(h.Contents.Value, c.want)):
			t.Errorf("line %d, %q: hover = %+v, want %s", c.line, c.needle, h, c.want)
		}
	}
}
