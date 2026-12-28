package analyzer

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

type oneClassLoader struct{ fqn, uri, source string }

func (l oneClassLoader) Load(fqn string) (symbols.LoadedClass, bool) {
	return symbols.LoadedClass{URI: l.uri, Source: l.source, From: symbols.SourceVendor}, fqn == l.fqn
}

func (oneClassLoader) Loaded(symbols.LoadedClass) {}

func TestWorkspaceSymbolsFindsAClassNotIndexedYet(t *testing.T) {
	idx := symbols.NewIndex()
	idx.SetClassLoader(oneClassLoader{`Lib\Status`, "file:///vendor/lib/Status.php", "<?php\nnamespace Lib;\n\nenum Status {}\n"})
	idx.SetLoadableClasses([]string{`Lib\Status`})

	results := NewAnalyzer(idx, nil).GetWorkspaceSymbols("stat")
	if len(results) != 1 {
		t.Fatalf("found %+v, want the enum", results)
	}
	got := results[0]
	if got.Name != "Status" || got.Kind != protocol.SymbolKindEnum || got.Location.URI != "file:///vendor/lib/Status.php" || got.Location.Range.Start.Line != 3 {
		t.Errorf("found %+v, want the enum where it is declared", got)
	}
}
