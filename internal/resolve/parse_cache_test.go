package resolve

import (
	"fmt"
	"testing"
)

func TestParsedTypesAreSharedByText(t *testing.T) {
	r := &Resolver{Engine: &Engine{}}
	a, b := r.written("array<int, Foo|Bar>"), r.written("array<int, Foo|Bar>")
	if a.Shared == nil || a.Shared != b.Shared {
		t.Error("the same text is parsed twice")
	}
	if got := r.parseType("array<int, Foo|Bar>").FullString(); got != "array<int, Foo|Bar>" {
		t.Errorf("read as %q", got)
	}
	if !r.parseType("").IsEmpty() || r.written("").Shared != nil {
		t.Error("no text reads as a type")
	}
}

func TestParsedTypesStayBounded(t *testing.T) {
	r := &Resolver{Engine: &Engine{}}
	for i := range parseCacheSize + 10 {
		if got := r.parseType(fmt.Sprintf("Foo%d|null", i)); got.FQN != fmt.Sprintf("Foo%d", i) || !got.Nullable {
			t.Fatalf("type %d reads as %q", i, got.FullString())
		}
	}
	if n := len(r.parsed.types); n > parseCacheSize {
		t.Errorf("%d types are kept, want %d at most", n, parseCacheSize)
	}
}
