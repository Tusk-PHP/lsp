package symbols

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/parser/token"
)

// A class a file stands for is its own until its text changes.
func TestDeclareClass(t *testing.T) {
	idx := NewIndex()
	const uri = "file:///a.blade.php"
	class := &parser.ParseFile("<?php\nclass Made extends Base { public int $a = 1; }", token.Latest).Classes[0]
	idx.IndexFile("file:///base.php", "<?php\nclass Base {}\n")
	idx.IndexFile(uri, "<?php state('a');\n")
	idx.DeclareClass(uri, class)
	first := idx.Lookup("Made")
	idx.DeclareClass(uri, class)
	if first == nil || idx.Lookup("Made") != first || idx.Lookup("Made::$a") == nil || len(idx.GetDescendants("Base")) != 1 || len(idx.GetFileSymbols(uri)) != 2 {
		t.Fatalf("declared: %+v, %v", first, idx.GetFileSymbols(uri))
	}
	if m := idx.Lookup("Made::$a"); first.Source != SourceGenerated || m.Source != SourceGenerated {
		t.Errorf("no code declares it: %v %v", first.Source, m.Source)
	}
	idx.IndexFile(uri, "<?php state('a');\n")
	if idx.Lookup("Made") == nil {
		t.Error("the same text keeps it")
	}
	idx.IndexFile(uri, "<?php state('b');\n")
	if idx.Lookup("Made") != nil || idx.Lookup("Made::$a") != nil || len(idx.GetDescendants("Base")) != 0 {
		t.Error("other text drops it")
	}
}
