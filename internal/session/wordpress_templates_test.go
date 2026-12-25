package session

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/workspace"
)

// The themes a workspace reads are the ones completion and definition use.
func TestWordPressTemplatesAreWiredTogether(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "style.css"), []byte("/*\nTheme Name: Shop\n*/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ws := workspace.New(workspace.Options{RootPath: root, Framework: "wordpress"})
	s := New(ws, Options{})
	single, content := symbols.PathToURI(filepath.Join(root, "single.php")), symbols.PathToURI(filepath.Join(root, "content.php"))
	const src = "<?php\nget_template_part('content');\n"
	ws.IndexFile(single, src)
	ws.IndexFile(content, "")
	if loc := s.Analyzer().FindDefinition(single, src, position(t, src, "content", false)); loc == nil || loc.URI != content {
		t.Errorf("definition = %+v, want %s", loc, content)
	}
	items := s.Completion().GetCompletions(single, src, position(t, src, "'con", true))
	if !slices.ContainsFunc(items, func(it protocol.CompletionItem) bool { return it.Label == "content" }) {
		t.Errorf("completion = %+v", items)
	}
}
