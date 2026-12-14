package analyzer

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/container"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// References to a class include where a Magento project's di.xml names it;
// a member's don't, nor a class di.xml never names.
func TestReferencesIncludeDIMentions(t *testing.T) {
	root := t.TempDir()
	di := filepath.Join(root, "app", "etc", "di.xml")
	if err := os.MkdirAll(filepath.Dir(di), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(di, []byte("<config>\n  <type name=\"Shop\\Repo\"><plugin name=\"p\" type=\"Shop\\Sync\"/></type>\n</config>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	idx := symbols.NewIndex()
	const uri = "file:///shop/Sync.php"
	const src = "<?php\nnamespace Shop;\nclass Sync { public function afterSave() {} }\nclass Other {}\n"
	idx.IndexFile(uri, src)
	ca := container.NewContainerAnalyzer(idx, root, "magento")
	if err := ca.Analyze(); err != nil {
		t.Fatal(err)
	}
	a := NewAnalyzer(idx, ca)

	want := protocol.Location{
		URI:   symbols.PathToURI(di),
		Range: protocol.Range{Start: protocol.Position{Line: 1, Character: 48}, End: protocol.Position{Line: 1, Character: 57}},
	}
	found := false
	for _, loc := range a.FindReferences(uri, src, protocol.Position{Line: 2, Character: 7}) {
		found = found || loc == want
	}
	if !found {
		t.Errorf("references to Sync = %v, want %v among them", a.FindReferences(uri, src, protocol.Position{Line: 2, Character: 7}), want)
	}
	for _, pos := range []protocol.Position{{Line: 2, Character: 30}, {Line: 3, Character: 7}} {
		for _, loc := range a.FindReferences(uri, src, pos) {
			if loc.URI == want.URI {
				t.Errorf("references at %v include di.xml: %v", pos, loc)
			}
		}
	}
}
