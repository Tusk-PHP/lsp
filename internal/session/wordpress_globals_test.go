package session

import (
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/workspace"
)

const wpdbStub = "<?php\nclass wpdb {\n    /** @var string */\n    public $prefix;\n    public function get_results($query = null) { return []; }\n}\n"

func wordpressSession(t *testing.T, framework string) *Session {
	t.Helper()
	ws := workspace.New(workspace.Options{RootPath: t.TempDir(), Framework: framework})
	ws.Index.IndexFile("file:///wp/wp-includes/class-wpdb.php", wpdbStub)
	return New(ws, Options{})
}

// position returns the position of the first marker in src, after the
// marker's own text when after is set.
func position(t *testing.T, src, marker string, after bool) protocol.Position {
	t.Helper()
	i := strings.Index(src, marker)
	if i < 0 {
		t.Fatalf("no %q in the source", marker)
	}
	if after {
		i += len(marker)
	}
	line := strings.Count(src[:i], "\n")
	return protocol.Position{Line: line, Character: i - strings.LastIndex(src[:i], "\n") - 1}
}

// In WordPress, `global $wpdb;` brings in the wpdb WordPress sets up: hover
// shows its class, its members complete, and they go to their definition.
func TestWordPressGlobalsAreTyped(t *testing.T) {
	s := wordpressSession(t, "wordpress")
	const uri = "file:///plugin/plugin.php"
	src := "<?php\nnamespace Acme;\nfunction tables() {\n    global $wpdb;\n    return $wpdb->prefix . 'orders';\n}\n"

	hover := s.Hover().GetHover(uri, src, position(t, src, "$wpdb->", false))
	if hover == nil || !strings.Contains(hover.Contents.Value, "wpdb") || strings.Contains(hover.Contents.Value, "mixed") {
		t.Errorf("hover on $wpdb = %+v, want its class wpdb", hover)
	}

	loc := s.Analyzer().FindDefinition(uri, src, position(t, src, "prefix", false))
	if loc == nil || loc.URI != "file:///wp/wp-includes/class-wpdb.php" {
		t.Errorf("definition of $wpdb->prefix = %+v, want wpdb's property", loc)
	}

	completing := "<?php\nfunction tables() {\n    global $wpdb;\n    $wpdb->\n}\n"
	var labels []string
	for _, item := range s.Completion().GetCompletions(uri, completing, position(t, completing, "$wpdb->", true)) {
		labels = append(labels, item.Label)
	}
	if !slices.Contains(labels, "prefix") || !slices.Contains(labels, "get_results") {
		t.Errorf("completion after $wpdb-> = %v, want wpdb's members", labels)
	}
}

// A global keeps its WordPress type only until code gives it another value,
// is typed only once the `global` statement has brought it in, and isn't
// typed outside WordPress.
func TestWordPressGlobalsYieldToTheCode(t *testing.T) {
	hoverOn := func(s *Session, src, marker string) string {
		t.Helper()
		h := s.Hover().GetHover("file:///plugin/a.php", src, position(t, src, marker, false))
		if h == nil {
			return ""
		}
		return h.Contents.Value
	}
	wp := wordpressSession(t, "wordpress")

	reassigned := "<?php\nclass Other {}\nfunction f() {\n    global $wpdb;\n    $wpdb = new Other();\n    $wpdb->x;\n}\n"
	if got := hoverOn(wp, reassigned, "$wpdb->x"); !strings.Contains(got, "Other") {
		t.Errorf("a global given a new value: hover %q, want Other", got)
	}
	notGlobal := "<?php\nfunction f() {\n    $wpdb->x;\n}\n"
	if got := hoverOn(wp, notGlobal, "$wpdb->x"); strings.Contains(got, "wpdb ") && !strings.Contains(got, "mixed") {
		t.Errorf("a variable no global statement brings in: hover %q, want it untyped", got)
	}
	unknown := "<?php\nfunction f() {\n    global $acme_thing;\n    $acme_thing->x;\n}\n"
	if got := hoverOn(wp, unknown, "$acme_thing->x"); strings.Contains(got, "wpdb") {
		t.Errorf("a global WordPress doesn't set up: hover %q", got)
	}

	plain := wordpressSession(t, "none")
	src := "<?php\nfunction f() {\n    global $wpdb;\n    $wpdb->prefix;\n}\n"
	if got := hoverOn(plain, src, "$wpdb->prefix"); strings.Contains(got, "wpdb $wpdb") {
		t.Errorf("outside WordPress: hover %q, want $wpdb untyped", got)
	}
}
