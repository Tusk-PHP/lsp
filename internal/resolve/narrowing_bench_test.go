package resolve

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/token"
)

// BenchmarkNarrowedReads types two variables at 60 reads each: one tested
// before every read, and one no test is about.
func BenchmarkNarrowedReads(b *testing.B) {
	var src strings.Builder
	src.WriteString("<?php\nnamespace App;\nclass User {}\nfunction run(User|string|array|null $x, User $u, int $n): void {\n")
	tests := []string{"is_string($x)", "isset($x)", "!empty($x)", "is_array($x) && count($x) > $n", "$x instanceof User", "strlen('a') > $n"}
	for i := range 60 {
		fmt.Fprintf(&src, "    if (%s) {\n        echo $x;\n        echo $u;\n    }\n", tests[i%len(tests)])
	}
	src.WriteString("}\n")
	idx := symbols.NewIndex()
	idx.RegisterBuiltins()
	idx.IndexFile("file:///a.php", src.String())
	file := parser.ParseFile(src.String(), token.Latest)
	lines := SplitLines(src.String())
	engine := NewEngine(idx)
	for _, name := range []string{"$x", "$u"} {
		b.Run(strings.TrimPrefix(name, "$"), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				r := engine.Resolver()
				for i := range 60 {
					line := 5 + 4*i
					if name == "$u" {
						line++
					}
					if r.ResolveVariableTypeTyped(name, lines, textpos.Position{Line: line, Character: 14}, file).IsEmpty() {
						b.Fatalf("%s has no type at line %d", name, line+1)
					}
				}
			}
		})
	}
}
