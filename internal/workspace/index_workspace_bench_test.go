package workspace

import (
	"io"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/config"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// BenchmarkIndexWorkspace measures the project pass over 2,000 small
// classes, the per-file path progress reporting counts in.
func BenchmarkIndexWorkspace(b *testing.B) {
	root := b.TempDir()
	for i := range 2000 {
		dir := filepath.Join(root, "src", "Module"+strconv.Itoa(i/50))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			b.Fatal(err)
		}
		name := "Service" + strconv.Itoa(i)
		src := "<?php\nnamespace App\\Module;\nclass " + name + "\n{\n    public function run(array $items): array { return $items; }\n    private int $count = 0;\n}\n"
		if err := os.WriteFile(filepath.Join(dir, name+".php"), []byte(src), 0o644); err != nil {
			b.Fatal(err)
		}
	}
	cfg := config.DefaultConfig()
	off := false
	cfg.DatabaseEnabled = &off
	b.ReportAllocs()
	for b.Loop() {
		ws := New(Options{RootPath: root, Framework: "none", Config: cfg, Logger: log.New(io.Discard, "", 0), BuiltinProfile: symbols.BuiltinProfile{PHPVersion: "8.3"}})
		if got := ws.IndexWorkspace().Count; got != 2000 {
			b.Fatalf("indexed %d files, want 2000", got)
		}
	}
}
