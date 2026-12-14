package workspace

import (
	"testing"

	frameworkwordpress "github.com/Tusk-PHP/lsp/internal/framework/wordpress"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// A WordPress workspace knows WP-CLI's API from the embedded stubs, as
// built-in declarations that don't link to the PHP manual and stay when the
// PHP profile changes; another workspace doesn't.
func TestWordPressWorkspaceKnowsWPCLI(t *testing.T) {
	ws := New(Options{RootPath: t.TempDir(), Framework: "wordpress"})
	for _, fqn := range []string{"WP_CLI", `WP_CLI\Formatter`, `WP_CLI\Utils\format_items`, `WP_CLI\Utils\get_flag_value`, "WP_CLI::log"} {
		sym := ws.Index.Lookup(fqn)
		if sym == nil {
			t.Errorf("%s is unknown in a WordPress workspace", fqn)
			continue
		}
		if sym.Source != symbols.SourceBuiltin || sym.URI != frameworkwordpress.WPCLIStubsURI {
			t.Errorf("%s comes from %q (source %v), want the WP-CLI stubs as a builtin", fqn, sym.URI, sym.Source)
		}
	}
	if url := symbols.PHPManualURL(ws.Index.Lookup("WP_CLI"), nil, ""); url != "" {
		t.Errorf("WP_CLI links to the PHP manual: %s", url)
	}
	if url := symbols.PHPManualURL(ws.Index.Lookup("ArrayObject"), nil, ""); url == "" {
		t.Error("PHP's own classes lost their manual link")
	}

	ws.Index.ReplaceBuiltins(symbols.BuiltinProfile{PHPVersion: "8.1"})
	if ws.Index.Lookup("WP_CLI") == nil {
		t.Error("a new PHP profile dropped the WP-CLI stubs")
	}

	if other := New(Options{RootPath: t.TempDir(), Framework: "laravel"}); other.Index.Lookup("WP_CLI") != nil {
		t.Error("a Laravel workspace knows WP_CLI")
	}
}

// A WP-CLI the project has installed wins over the stubs.
func TestInstalledWPCLIWinsOverTheStubs(t *testing.T) {
	ws := New(Options{RootPath: t.TempDir(), Framework: "wordpress"})
	const uri = "file:///site/vendor/wp-cli/wp-cli/php/class-wp-cli.php"
	ws.Index.IndexFileWithSource(uri, "<?php\nclass WP_CLI {\n    public static function readline($prompt) {}\n}\n", symbols.SourceVendor)
	if sym := ws.Index.Lookup("WP_CLI"); sym == nil || sym.URI != uri {
		t.Fatalf("WP_CLI = %+v, want the installed class", sym)
	}
	if sym := ws.Index.Lookup("WP_CLI::readline"); sym == nil || sym.URI != uri {
		t.Errorf("WP_CLI::readline = %+v, want the installed method", sym)
	}
}
