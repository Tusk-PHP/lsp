package analyzer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/workspace"
)

func BenchmarkCallHierarchyLaravel(b *testing.B) {
	root, err := filepath.Abs(filepath.Join("..", "..", "testdata", "laravel"))
	if err != nil {
		b.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "vendor", "laravel", "framework")); err != nil {
		b.Skip("testdata/laravel/vendor is missing: run `composer install --working-dir testdata/laravel`")
	}
	ws := workspace.New(workspace.Options{RootPath: root, Framework: "laravel"})
	ws.IndexWorkspace()
	ws.IndexComposerDependencies()
	a := NewAnalyzer(ws.Index, nil)
	path := filepath.Join(root, "vendor", "laravel", "framework", "src", "Illuminate", "Collections", "Collection.php")
	content, err := os.ReadFile(path)
	if err != nil {
		b.Fatal(err)
	}
	source := string(content)
	needle := "public function map"
	i := strings.Index(source, needle) + len(needle) - 1
	items := a.PrepareCallHierarchy(symbols.PathToURI(path), source, protocol.Position{Line: strings.Count(source[:i], "\n"), Character: i - strings.LastIndex(source[:i], "\n") - 1})
	if len(items) != 1 {
		b.Fatalf("prepare on Collection::map: %+v", items)
	}
	b.Run("incoming", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if calls, _ := a.IncomingCalls(context.Background(), items[0], nil); len(calls) == 0 {
				b.Fatal("Collection::map has callers")
			}
		}
	})
	b.Run("outgoing", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if len(a.OutgoingCalls(items[0], nil)) == 0 {
				b.Fatal("Collection::map calls methods")
			}
		}
	})
}
