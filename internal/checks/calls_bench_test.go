package checks

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/token"
)

type callBenchmark struct {
	index    *symbols.Index
	file     *parser.FileNode
	source   string
	resolver TypeResolver
}

func newCallBenchmark() callBenchmark {
	idx := symbols.NewIndex()
	idx.RegisterBuiltins()
	idx.IndexFile("file:///lib.php", `<?php
namespace App;
class Repo { public function find(int $id): ?User { return null; } }
class User {
    public function rename(string $name): void {}
    public function repo(): Repo { return new Repo(); }
    #[\Deprecated]
    public function retire(): void {}
}
function score(int $a, int $b = 0): int { return $a + $b; }
`)
	var src strings.Builder
	src.WriteString("<?php\nnamespace App;\nclass Service {\n    public function __construct(private Repo $repo, private User $user) {}\n    public function run(int $id): void {\n")
	for range 200 {
		src.WriteString("        $this->repo->find($id);\n        $this->user->repo()->find($id)?->rename('x');\n        score($id, score(1));\n")
	}
	src.WriteString("        $this->user->rename(name: 'y');\n        $this->user->retire();\n    }\n}\n")
	source := src.String()
	idx.IndexFile("file:///service.php", source)
	types := resolve.NewEngine(idx)
	return callBenchmark{
		index:    idx,
		file:     parser.ParseFile(source, token.Latest),
		source:   source,
		resolver: types.DiagnosticType,
	}
}

func BenchmarkUnknownNamedArgument(b *testing.B) {
	bench := newCallBenchmark()
	b.ReportAllocs()
	for b.Loop() {
		r := &UnknownNamedArgumentRule{TypeResolver: bench.resolver, Shared: &Shared{}}
		if len(r.Check(bench.file, bench.source, bench.index)) != 0 {
			b.Fatal("the benchmark file has no unknown named argument")
		}
	}
}

func BenchmarkArgumentCount(b *testing.B) {
	bench := newCallBenchmark()
	b.ReportAllocs()
	for b.Loop() {
		r := &ArgumentCountRule{TypeResolver: bench.resolver, Shared: &Shared{}}
		if len(r.Check(bench.file, bench.source, bench.index)) != 0 {
			b.Fatal("every call in the benchmark file has the right number of arguments")
		}
	}
}

func BenchmarkDeprecatedUsage(b *testing.B) {
	bench := newCallBenchmark()
	b.ReportAllocs()
	for b.Loop() {
		r := &DeprecatedUsageRule{TypeResolver: bench.resolver, Uses: &MemberUseCache{Shared: &Shared{}}}
		if got := r.Check(bench.file, bench.source, bench.index); len(got) != 1 {
			b.Fatalf("the benchmark file calls one deprecated method, got %d findings", len(got))
		}
	}
}

func BenchmarkBuiltinUnavailable(b *testing.B) {
	var src strings.Builder
	src.WriteString("<?php\nnamespace App;\nclass Report {\n    public function __construct(private \\mysqli_stmt $stmt, private \\SplFileObject $file, private Repo $repo) {}\n    public function run(int $id): void {\n")
	for range 200 {
		src.WriteString("        $this->stmt->execute();\n        $this->file->fputcsv([$id], ';');\n        $this->repo->execute($id);\n        strlen('x');\n")
	}
	src.WriteString("    }\n}\nclass Repo { public function execute(int $id): void {} }\n")
	source := src.String()
	idx := symbols.NewIndex()
	idx.RegisterBuiltinsForProfile(symbols.BuiltinProfile{PHPVersion: "8.0"})
	idx.IndexFile("file:///report.php", source)
	file := parser.ParseFile(source, token.Latest)
	types := resolve.NewEngine(idx)
	for _, bench := range []struct {
		name string
		on   bool
	}{{"off", false}, {"on", true}} {
		b.Run(bench.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				r := &BuiltinUnavailableRule{PHPVersion: "8.0", SignatureDeltas: bench.on, TypeResolver: types.DiagnosticType, Shared: &Shared{}}
				if len(r.Check(file, source, idx)) != 0 {
					b.Fatal("PHP 8.0 takes every call in the benchmark file")
				}
			}
		})
	}
}
