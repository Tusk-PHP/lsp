package analyzer

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/workspace"
)

func BenchmarkTypeHierarchyLaravel(b *testing.B) {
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
	item := protocol.TypeHierarchyItem{Data: protocol.TypeHierarchyData{FQN: `Illuminate\Support\ServiceProvider`}}
	b.ReportAllocs()
	n := 0
	for b.Loop() {
		items, _ := a.Subtypes(context.Background(), item, nil)
		if n = len(items); n < 10 {
			b.Fatalf("ServiceProvider has %d subtypes", n)
		}
	}
	b.ReportMetric(float64(n), "items")
}
