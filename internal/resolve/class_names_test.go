package resolve

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestClassLooksInImportsAndItsNamespaceOnly(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///a.php", "<?php\nnamespace Other;\nclass Box {}\nfunction Go() {}\n")
	idx.IndexFile("file:///b.php", "<?php\nclass Top {}\nfunction Own() {}\n")
	idx.IndexFile("file:///c.php", "<?php\nnamespace App;\nclass Own {}\n")
	r := NewResolver(idx)
	app := &parser.FileNode{Namespace: "App", Uses: []parser.UseNode{
		{FullName: `Other\Box`, Alias: "Crate", Kind: "class"},
		{FullName: "Top", Alias: "Lid", Kind: "function"},
	}}
	for name, want := range map[string]string{
		"Own": `App\Own`, "OWN": `App\Own`, `namespace\Own`: `App\Own`, `\Top`: "Top", "crate": `Other\Box`, `\Other\Box`: `Other\Box`,
		"Box": "", "Top": "", "Lid": "", `Other\Box`: "", `\Other\Go`: "", "": "",
	} {
		got := ""
		if sym := r.Class(name, app); sym != nil {
			got = sym.FQN
		}
		if got != want {
			t.Errorf("Class(%q) = %q, want %q", name, got, want)
		}
	}
	if sym := r.Class("Top", &parser.FileNode{}); sym == nil || sym.FQN != "Top" {
		t.Errorf("without a namespace a bare name is the global class, got %+v", sym)
	}
	if sym := r.Function(`other\go`); sym == nil || sym.FQN != `Other\Go` {
		t.Errorf("Function = %+v, want Other\\Go", sym)
	}
	for _, fqn := range []string{"Go", `Other\Box`, `App\Own`} {
		if sym := r.Function(fqn); sym != nil {
			t.Errorf("Function(%q) = %+v, want nothing", fqn, sym)
		}
	}
}
