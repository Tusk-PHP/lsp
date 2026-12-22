package analyzer

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/workspace"
)

func BenchmarkCodeLensLaravel(b *testing.B) {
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
	uri, source := symbols.PathToURI(path), string(content)
	b.Run("list", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if len(a.CodeLenses(uri, source)) < 100 {
				b.Fatal("Collection has more than a hundred methods")
			}
		}
	})
	for _, c := range []struct {
		name string
		data protocol.CodeLensData
	}{
		{"resolve project class", protocol.CodeLensData{FQN: `App\Models\User`}},
		{"resolve common method", protocol.CodeLensData{FQN: `Illuminate\Support\Collection::map`}},
		{"resolve implementations", protocol.CodeLensData{FQN: `Illuminate\Contracts\Support\Arrayable`, Implementations: true}},
	} {
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if len(a.CodeLensLocations(context.Background(), c.data, nil).Locations) == 0 {
					b.Fatal("nothing found")
				}
			}
		})
	}
}
