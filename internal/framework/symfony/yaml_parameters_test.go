package symfony

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/textpos"
)

func TestYAMLParameterAt(t *testing.T) {
	tests := []struct {
		name string
		line string // | marks the cursor
		want string // kind:name:partial:close, or "" for none
	}{
		{"single-quoted, closed", `    $from: '%app.adm|in_email%'`, "param:app.admin_email:app.adm:"},
		{"single-quoted, open", `    $from: '%app.|'`, "param:app.:app.:%"},
		{"double-quoted", `    $from: "%app.|admin%"`, "param:app.admin:app.:"},
		{"plain scalar", `    dir: %kernel.project_dir|%/var`, "param:kernel.project_dir:kernel.project_dir:"},
		{"plain, inside a longer scalar", `    path: /srv/%kern|el.cache_dir%/x`, "param:kernel.cache_dir:kern:"},
		{"right after the percent", `    a: '%|'`, "param:::%"},
		{"second reference", `    a: '%a%/%b|c%'`, "param:bc:b:"},
		{"flow sequence", `    args: ['%a%', '%b|%']`, "param:b:b:"},
		{"env", `    $dsn: '%env(MAILER|_DSN)%'`, "env:MAILER_DSN:MAILER:"},
		{"env with processors", `    $port: '%env(resolve:int:PO|RT)%'`, "env:PORT:PO:"},
		{"env, open", `    $port: '%env(int:AP|'`, "env:AP:AP:)%"},
		{"env, typed up to the paren", `    $port: '%env(|'`, "env:::)%"},
		{"env prefix still typed", `    $port: '%en|'`, "param:en:en:%"},
		{"cursor in the processor", `    $port: '%env(in|t:PORT)%'`, "env:PORT:in:"},
		{"escaped percent", `    a: '100%%|'`, ""},
		{"escaped percent then a reference", `    a: '%%%b|%'`, "param:b:b:"},
		{"after the reference", `    a: '%a%|'`, ""},
		{"before the reference", `    a: '|%a%'`, ""},
		{"outside quotes", `    a|: '%a%'`, ""},
		{"no percent", `    a: 'he|llo'`, ""},
		{"comment", `    a: b # '%a|%'`, ""},
		{"hash inside a quoted scalar", `    a: '#%a|%'`, "param:a:a:"},
		{"escaped quote before", `    a: 'it''s %a|%'`, "param:a:a:"},
		{"apostrophe in a plain scalar", `    a: it's %a|%`, "param:a:a:"},
		{"whitespace ends a name", `    a: '%a b|%'`, ""},
		{"CRLF line", "    a: '%a|%'\r", "param:a:a:"},
		{"escaped quote in a double-quoted scalar", `    a: "say \"%a|%\""`, "param:a:a:"},
		{"after the env paren", `    a: '%env(FOO)|%'`, ""},
		{"env closed without a paren", `    a: '%env(FO|%'`, "env:FO:FO:)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			col := strings.Index(tt.line, "|")
			line := tt.line[:col] + tt.line[col+1:]
			ctx, ok := YAMLParameterAt(line, col)
			got := ""
			if ok {
				kind := "param"
				if ctx.Kind == ParameterEnv {
					kind = "env"
				}
				got = kind + ":" + ctx.Name + ":" + ctx.Partial + ":" + ctx.Close
			}
			if got != tt.want {
				t.Errorf("YAMLParameterAt(%q) = %q, want %q", tt.line, got, tt.want)
			}
		})
	}
}

func TestIsConfigYAML(t *testing.T) {
	for path, want := range map[string]bool{
		"file:///app/config/services.yaml":                      true,
		"file:///app/config/packages/doctrine.yml":              true,
		"file:///app/vendor/acme/bundle/Resources/config/x.yml": true,
		"file:///app/.github/workflows/ci.yaml":                 false,
		"file:///app/config/services.php":                       false,
		"file:///app/translations/messages.en.yaml":             false,
	} {
		if got := IsConfigYAML(path); got != want {
			t.Errorf("IsConfigYAML(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestYAMLParameterAtOutOfRange(t *testing.T) {
	for _, col := range []int{-1, 10} {
		if _, ok := YAMLParameterAt("a: '%b%'", col); ok {
			t.Errorf("column %d: got a reference", col)
		}
	}
}

func TestYAMLParameterIn(t *testing.T) {
	src := "parameters:\n    a: '%app.port%'\n    b: '%env(PORT)%'"
	if ctx, ok := YAMLParameterIn(src, textpos.Position{Line: 1, Character: 10}); !ok || ctx.Name != "app.port" {
		t.Errorf("line 1: got %+v, %v", ctx, ok)
	}
	if ctx, ok := YAMLParameterIn(src, textpos.Position{Line: 2, Character: 14}); !ok || ctx.Name != "PORT" || ctx.Kind != ParameterEnv {
		t.Errorf("last line: got %+v, %v", ctx, ok)
	}
	if _, ok := YAMLParameterIn(src, textpos.Position{Line: 5, Character: 0}); ok {
		t.Error("a line past the end: got a reference")
	}
}
