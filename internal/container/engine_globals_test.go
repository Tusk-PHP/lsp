package container

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// An engine for a WordPress project types WordPress's globals; one for
// another framework, or with no container, doesn't.
func TestNewEngineSetsGlobalTypeForWordPress(t *testing.T) {
	idx := symbols.NewIndex()
	wp := NewEngine(idx, NewContainerAnalyzer(idx, t.TempDir(), "wordpress"))
	if wp.GlobalType == nil || wp.GlobalType("$wpdb") != `\wpdb` {
		t.Error("a WordPress engine doesn't type $wpdb")
	}
	if NewEngine(idx, NewContainerAnalyzer(idx, t.TempDir(), "laravel")).GlobalType != nil {
		t.Error("a Laravel engine types WordPress globals")
	}
	if NewEngine(idx, nil).GlobalType != nil {
		t.Error("an engine with no container types WordPress globals")
	}
}
