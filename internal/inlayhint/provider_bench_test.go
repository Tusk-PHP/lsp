package inlayhint

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func BenchmarkInlayHintsEloquentBuilder(b *testing.B) {
	path := filepath.Join(projectRoot(), "..", "laravel", "vendor", "laravel", "framework", "src", "Illuminate", "Database", "Eloquent", "Builder.php")
	data, err := os.ReadFile(path)
	if err != nil {
		b.Skipf("testdata/laravel/vendor is missing (run `composer install --working-dir testdata/laravel`): %v", err)
	}
	benchmarkInlayHints(b, "file:///vendor/Builder.php", string(data))
}

func BenchmarkInlayHintsHintsFixture(b *testing.B) {
	path := filepath.Join(localTestdata(), "hints.php")
	data, err := os.ReadFile(path)
	if err != nil {
		b.Fatalf("read %s: %v", path, err)
	}
	benchmarkInlayHints(b, "file:///app/hints.php", string(data))
}

// BenchmarkInlayHintsScreen asks for the hints of 60 lines in the middle of a
// file of several thousand.
func BenchmarkInlayHintsScreen(b *testing.B) {
	for name, file := range longFiles(b) {
		b.Run(name, func(b *testing.B) {
			p := setupProvider(b, file.uri, file.source)
			middle := strings.Count(file.source, "\n") / 2
			b.ReportAllocs()
			for b.Loop() {
				p.GetInlayHintsIn(file.uri, file.source, lineRange(middle, middle+60), everyHintCfg())
			}
		})
		// As after an edit, with nothing about the file resolved yet.
		b.Run(name+"/first", func(b *testing.B) {
			p := setupProvider(b, file.uri, file.source)
			middle := strings.Count(file.source, "\n") / 2
			b.ReportAllocs()
			for b.Loop() {
				NewProvider(p.index, nil).GetInlayHintsIn(file.uri, file.source, lineRange(middle, middle+60), everyHintCfg())
			}
		})
	}
}

func BenchmarkInlayHintsWholeLongFile(b *testing.B) {
	for name, file := range longFiles(b) {
		b.Run(name, func(b *testing.B) { benchmarkInlayHints(b, file.uri, file.source) })
	}
}

type benchFile struct{ uri, source string }

func longFiles(b *testing.B) map[string]benchFile {
	b.Helper()
	files := map[string]benchFile{"Generated": {"file:///app/Long.php", longSource(400)}}
	path := filepath.Join(projectRoot(), "..", "laravel", "vendor", "laravel", "framework", "src", "Illuminate", "Database", "Query", "Builder.php")
	if data, err := os.ReadFile(path); err == nil {
		files["QueryBuilder"] = benchFile{"file:///vendor/QueryBuilder.php", string(data)}
	}
	return files
}

func benchmarkInlayHints(b *testing.B, uri, source string) {
	p := setupProvider(b, uri, source)
	cfg := allCfg()
	cfg.SuppressSingleParam = false
	cfg.SuppressNameMatch = false
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		p.GetInlayHints(uri, source, cfg)
	}
}
