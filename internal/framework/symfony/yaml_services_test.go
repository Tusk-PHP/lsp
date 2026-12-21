package symfony

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// The `@id` reference at a column of a YAML line; | marks the cursor.
func TestYAMLServiceAt(t *testing.T) {
	for line, want := range map[string]string{
		"    arguments: ['@entity_type.ma|nager', '@x']":  "entity_type.manager entity_type.ma",
		"    arguments: ['@a', '@cur|']":                  "cur cur",
		"    arguments: [\"@|\"]":                         " ",
		"  Drupal\\Core\\Foo: '@foo.b|ar'":                "foo.bar foo.b",
		"  - '@?logger.chan|nel.php'":                     "logger.channel.php logger.chan",
		"    alias: @App\\Mai|ler":                        `App\Mailer App\Mai`,
		"    factory: ['@logger.factory', 'g|et']":        "",
		"    arguments: ['@@escap|ed']":                   "",
		"    email: 'admin@examp|le.com'":                 "",
		"    # arguments: ['@commen|ted']":                "",
		"    arguments: ['# not a comment', '@ser|vice']": "service ser",
		"    arguments: ['%app.para|m%']":                 "",
		`    arguments: ["a \" # b", '@ser|vice']`:        "service ser",
	} {
		col := strings.IndexByte(line, '|')
		ref, ok := YAMLServiceAt(strings.Replace(line, "|", "", 1), col)
		got := ""
		if ok {
			got = ref.Name + " " + ref.Partial
		}
		if got != want {
			t.Errorf("%s: got %q, want %q", line, got, want)
		}
	}
	src := "services:\n  a:\n    arguments: ['@b.c']\n"
	if ref, ok := YAMLServiceIn(src, textpos.Position{Line: 2, Character: 20}); !ok || ref.Name != "b.c" || ref.Partial != "b." {
		t.Errorf("YAMLServiceIn: got %+v, %v", ref, ok)
	}
	if ref, ok := YAMLServiceIn(src, textpos.Position{Line: 5, Character: 0}); ok {
		t.Errorf("YAMLServiceIn past the last line: got %+v", ref)
	}
	for _, col := range []int{-1, 100} {
		if ref, ok := YAMLServiceAt("  a: '@b'", col); ok {
			t.Errorf("YAMLServiceAt column %d: got %+v", col, ref)
		}
	}
}
