package resolve

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/token"
)

func TestConstantNamesFollowPHPsOrder(t *testing.T) {
	file := parser.ParseFile(`<?php
namespace App;

use Vendor\Lib;
use const Other\LIMIT;
use const Other\SIZE as WIDTH;
use function Other\helper;
`, token.Latest)
	for name, want := range map[string]string{
		"PHP_EOL":       `App\PHP_EOL PHP_EOL`,
		"LIMIT":         `Other\LIMIT`,
		"limit":         `App\limit limit`,
		"WIDTH":         `Other\SIZE`,
		"SIZE":          `App\SIZE SIZE`,
		"helper":        `App\helper helper`,
		"Lib":           `App\Lib Lib`,
		`Lib\LIMIT`:     `Vendor\Lib\LIMIT`,
		`lib\LIMIT`:     `Vendor\Lib\LIMIT`,
		`Sub\LIMIT`:     `App\Sub\LIMIT`,
		`namespace\MAX`: `App\MAX`,
		`\LIMIT`:        "LIMIT",
		`\Foo\LIMIT`:    `Foo\LIMIT`,
		"True":          "true",
		`\NULL`:         "null",
		`Lib\false`:     `Vendor\Lib\false`,
		"":              "",
		`\`:             "",
	} {
		if got := strings.Join(ConstantNames(name, file.NamespaceAt(7, 0)), " "); got != want {
			t.Errorf("ConstantNames(%q) = %q, want %q", name, got, want)
		}
	}
	if got := ConstantNames("LIMIT", nil); got != nil {
		t.Errorf("no namespace, no names: %q", got)
	}
}

func TestConstantFindsOnlyWhatPHPWould(t *testing.T) {
	idx := symbols.NewIndex()
	idx.RegisterBuiltins()
	idx.IndexFile("file:///foo.php", "<?php\nnamespace Foo;\nconst BARX = 1;\nconst BOTH = 1;\nclass Box { const SIZE = 1; }\n")
	idx.IndexFile("file:///global.php", "<?php\nconst BOTH = 2;\ndefine('APP_VERSION', '1');\n")
	r := NewResolver(idx)
	file := parser.ParseFile("<?php\nnamespace Foo;\n\nnamespace Other;\nuse const Foo\\BARX as IMPORTED;\nuse Foo as F;\n\n", token.Latest)
	const foo, other = 2, 6
	for _, c := range []struct {
		line       int
		name, want string
	}{
		{foo, "BARX", `Foo\BARX`},
		{foo, "BOTH", `Foo\BOTH`},
		{foo, "SIZE", ""},
		{foo, "Box", ""},
		{other, "BARX", ""},
		{other, "BOTH", "BOTH"},
		{other, "IMPORTED", `Foo\BARX`},
		{other, `F\BARX`, `Foo\BARX`},
		{other, `F\barx`, ""},
		{other, `\fOO\BARX`, `Foo\BARX`},
		{other, "APP_VERSION", "APP_VERSION"},
		{other, "PHP_EOL", "PHP_EOL"},
	} {
		got := ""
		if sym := r.Constant(c.name, file.NamespaceAt(c.line, 0)); sym != nil {
			got = sym.FQN
		}
		if got != c.want {
			t.Errorf("line %d: Constant(%q) = %q, want %q", c.line, c.name, got, c.want)
		}
	}
}
