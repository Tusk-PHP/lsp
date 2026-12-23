package hover

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// Hover shows what is_array(), isset() and an early return leave of a
// variable's type.
func TestHoverVariableAfterATypeCheck(t *testing.T) {
	source := `<?php
namespace App;
class User { public string $name = ''; }
function label(int|string|array $value): string {
    if (is_array($value)) {
        return implode(', ', $value);
    }
    return strtoupper($value);
}
function greet(?User $user): string {
    if (isset($user)) {
        return $user->name;
    }
    return 'guest';
}
`
	index := symbols.NewIndex()
	index.RegisterBuiltins()
	index.IndexFile("file:///app/CategoryController.php", source)
	provider := NewProvider(index, nil, "none")
	for _, c := range []struct{ line, word, want, not string }{
		{"implode", "$value", "array", "int"},
		{"strtoupper", "$value", "int|string", "array"},
		{"$user->name", "$user", "User", "?User"},
	} {
		got := hoverAt(t, provider, source, c.line, c.word)
		if !strings.Contains(got, c.want) || strings.Contains(got, c.not) {
			t.Errorf("hover on %s in %q: got %q, want %s without %s", c.word, c.line, got, c.want, c.not)
		}
	}
}
