package analyzer

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
)

const linkedEditingSource = `<?php
class Basket {
    private array $items = [];

    public function add(string $name, int $qty): void {
        $total = $qty * 2;
        $this->items[$name] = $total;
        echo "{$name}: $total ${qty}";
        $fn = function () use ($total, $qty) {
            return $total + $qty;
        };
        $double = fn($n) => $n * $qty;
    }

    public function names(): array {
        $out = compact('qty');
        return $this->items;
    }
}
$global = 1;
echo $global;
`

// linkedAt is the position of the nth (from 0) occurrence of needle in
// linkedEditingSource, moved by shift bytes.
func linkedAt(t *testing.T, needle string, nth, shift int) protocol.Position {
	t.Helper()
	offset := -1
	for i := 0; i <= nth; i++ {
		next := strings.Index(linkedEditingSource[offset+1:], needle)
		if next < 0 {
			t.Fatalf("%q #%d not in source", needle, nth)
		}
		offset += 1 + next
	}
	offset += shift
	line := strings.Count(linkedEditingSource[:offset], "\n")
	return protocol.Position{Line: line, Character: offset - strings.LastIndex(linkedEditingSource[:offset], "\n") - 1}
}

func TestLinkedEditingRanges(t *testing.T) {
	uri := "file:///linked.php"
	a, _ := setupRenameAnalyzer(map[string]string{uri: linkedEditingSource})
	lines := strings.Split(linkedEditingSource, "\n")
	text := func(r protocol.Range) string {
		if r.Start.Line != r.End.Line {
			t.Fatalf("range %v spans lines", r)
		}
		return lines[r.Start.Line][r.Start.Character:r.End.Character]
	}

	for _, tc := range []struct {
		name      string
		at        protocol.Position
		word      string
		wantCount int
	}{
		{"parameter", linkedAt(t, "$name", 0, 1), "name", 3},
		{"parameter, braced in a string too", linkedAt(t, "$qty", 1, 1), "qty", 6},
		{"cursor on a braced ${x}", linkedAt(t, "${qty}", 0, 3), "qty", 6},
		{"cursor at the end of a braced ${x}", linkedAt(t, "${qty}", 0, 5), "qty", 6},
		{"local", linkedAt(t, "$total", 0, 2), "total", 5},
		{"closure use", linkedAt(t, "$total", 3, 1), "total", 5},
		{"inside the closure", linkedAt(t, "$qty", 3, 1), "qty", 6},
		{"arrow function parameter", linkedAt(t, "fn($n", 0, 4), "n", 2},
		{"captured by an arrow function", linkedAt(t, "$qty", 4, 1), "qty", 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := a.LinkedEditingRanges(uri, linkedEditingSource, tc.at)
			if got == nil {
				t.Fatal("no linked ranges")
			}
			if got.WordPattern != variableNamePattern {
				t.Errorf("wordPattern = %q", got.WordPattern)
			}
			if len(got.Ranges) != tc.wantCount {
				t.Errorf("got %d ranges %v, want %d", len(got.Ranges), got.Ranges, tc.wantCount)
			}
			for _, r := range got.Ranges {
				if w := text(r); w != tc.word {
					t.Errorf("range %v covers %q, want %q", r, w, tc.word)
				}
			}
		})
	}

	for _, tc := range []struct {
		name string
		at   protocol.Position
	}{
		{"$this", linkedAt(t, "$this", 0, 2)},
		{"property access", linkedAt(t, "->items", 0, 3)},
		{"property declaration", linkedAt(t, "$items", 0, 2)},
		{"scope using compact()", linkedAt(t, "$out", 0, 2)},
		{"top of the file", linkedAt(t, "$global", 0, 2)},
		{"not a variable", linkedAt(t, "Basket", 0, 2)},
	} {
		t.Run(tc.name+" has none", func(t *testing.T) {
			if got := a.LinkedEditingRanges(uri, linkedEditingSource, tc.at); got != nil {
				t.Errorf("got %v, want nil", got)
			}
		})
	}
}
