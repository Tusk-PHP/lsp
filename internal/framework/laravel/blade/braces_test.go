package blade

import (
	"strings"
	"testing"

	phpparser "github.com/Tusk-PHP/parser/parser"
	"github.com/Tusk-PHP/parser/token"
)

func TestCompileWithBraces(t *testing.T) {
	const view = `@if ($a) 1 @elseif ($b) 2 @else 3 @endif
@foreach ($x as $y) @break @endforeach
@forelse ($x as $y) {{ $y }} @empty none @endforelse
@for ($i = 0; $i < 1; $i++) @endfor @while (false) @endwhile
@switch ($a) @case (1) @break @default x @endswitch`
	doc := CompileWith(view, CompileOptions{Braces: true})
	if !doc.Structured || len(phpparser.Parse(doc.PHP, token.Latest).Errors) != 0 {
		t.Fatalf("not PHP:\n%s", doc.PHP)
	}
	for _, alternative := range []string{"):\n", "else:", "endif", "endfor", "endwhile", "endswitch"} {
		if strings.Contains(doc.PHP, alternative) {
			t.Errorf("%q in\n%s", alternative, doc.PHP)
		}
	}
	at := strings.Index(doc.PHP, "$y )")
	if off, ok := doc.TemplateOffset(at); !ok || view[off:off+2] != "$y" {
		t.Errorf("$y is at %d, %v", off, ok)
	}
}
