package analyzer

import (
	"fmt"
	"testing"
)

// BenchmarkRenameSharedParameter renames a parameter that 500 classes, each in
// its own file with a call that names it, take from an interface.
func BenchmarkRenameSharedParameter(b *testing.B) {
	sources := map[string]string{shapeURI: "<?php\ninterface Shape { public function scale(float $by): void; }\n"}
	for i := range 500 {
		sources[fmt.Sprintf("file:///S%d.php", i)] = fmt.Sprintf("<?php\nclass S%d implements Shape { public function scale(float $by): void { echo $by; } }\nfunction f%d(Shape $s) { $s->scale(by: 1); }\n", i, i)
	}
	a, read := setupRenameAnalyzer(sources)
	src := sources["file:///S0.php"]
	at := positionOf(b, src, "$by")
	b.ReportAllocs()
	for b.Loop() {
		if edit, err := a.Rename(b.Context(), "file:///S0.php", src, at, "$factor", read); edit == nil || err != nil {
			b.Fatal(edit, err)
		}
	}
}
