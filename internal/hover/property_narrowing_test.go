package hover

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// Hover on a property shows what a test leaves of its type, and its declared
// type where nothing tests it.
func TestHoverPropertyAfterATest(t *testing.T) {
	source := `<?php
namespace App;
class User {}
class Admin extends User { public function grant(): void {} }
class Gate {
    private User $user;
    private static ?User $last = null;
    public function check(): void {
        echo 'declared', $this->user;
        if ($this->user instanceof Admin) {
            echo 'narrowed', $this->user;
            $this->user->grant();
        }
        if (self::$last !== null) {
            echo 'static', self::$last;
        }
        if (self::$last === null) {
            echo 'none', self::$last;
        }
    }
}
`
	index := symbols.NewIndex()
	index.RegisterBuiltins()
	index.IndexFile("file:///app/CategoryController.php", source)
	provider := NewProvider(index, nil, "none")
	for _, c := range []struct{ line, word, want, not string }{
		{"'declared'", "user", "User $user", "Admin"},
		{"'narrowed'", "user", "private Admin $user", ""},
		{"->grant()", "grant", `App\Admin::grant`, ""},
		{"'static'", "$last", "static User $last", "?User"},
		{"'none'", "$last", "static null $last", "User"},
	} {
		got := hoverAt(t, provider, source, c.line, c.word)
		if !strings.Contains(got, c.want) || c.not != "" && strings.Contains(got, c.not) {
			t.Errorf("hover on %s in %q: got %q, want %s without %s", c.word, c.line, got, c.want, c.not)
		}
	}
}
