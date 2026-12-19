package token

import (
	"strings"
	"testing"
)

var foldBenchNames = []string{"App\\Models\\User", "getAttribute", "illuminate\\support\\collection", "Str"}

func BenchmarkFoldName(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		for _, n := range foldBenchNames {
			_ = FoldName(n)
		}
	}
}

func BenchmarkStringsToLower(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		for _, n := range foldBenchNames {
			_ = strings.ToLower(n) // not a PHP name
		}
	}
}

func BenchmarkEqualFold(b *testing.B) {
	for i := 0; i < b.N; i++ {
		_ = EqualFold("App\\Models\\User", "app\\models\\user")
	}
}

func BenchmarkStringsEqualFold(b *testing.B) {
	for i := 0; i < b.N; i++ {
		_ = strings.EqualFold("App\\Models\\User", "app\\models\\user")
	}
}
