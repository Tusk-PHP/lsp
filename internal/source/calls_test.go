package sourcectx

import (
	"slices"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/textpos"
	phpparser "github.com/Tusk-PHP/parser/parser"
	"github.com/Tusk-PHP/parser/token"
)

func TestCallablesAndCallSites(t *testing.T) {
	src := `<?php
function top() { helper(); \App\Util\fmt(); $f = fn() => inner(); }
class A {
    public function run() {
        $this->go(); $this?->maybe(); static::make(); new \App\B(); new static();
        $name(); $this->$dyn(); (getFn())();
        array_map([$this, 'each'], []); usort($xs, [A::class, 'cmp']); $s = 'plain';
    }
    abstract public function todo();
}
`
	doc := NewDocument("file:///calls.php", src, phpparser.OnlyGrammar(token.Latest))
	text := func(r textpos.Range) string {
		lines := doc.Lines()
		if r.Start.Line != r.End.Line {
			t.Fatalf("multi-line name range %v", r)
		}
		return lines[r.Start.Line][r.Start.Character:r.End.Character]
	}

	var callables []string
	for _, c := range doc.Callables() {
		callables = append(callables, text(c.Name))
	}
	if want := []string{"top", "run", "todo"}; !slices.Equal(callables, want) {
		t.Errorf("callables: %v, want %v (closures and arrow functions aren't callables)", callables, want)
	}
	if top := doc.Callables()[0]; top.Range.Start.Line != 1 || top.Range.End.Line != 1 {
		t.Errorf("a callable's range spans its declaration: %v", top.Range)
	}

	var sites []string
	for _, s := range doc.CallSites() {
		name := text(s.Range)
		if s.New {
			name = "new " + name
		}
		sites = append(sites, name)
	}
	want := []string{"helper", "fmt", "inner", "go", "maybe", "make", "new B", "new static", "getFn", "array_map", "each", "usort", "cmp"}
	if !slices.Equal(sites, want) {
		t.Errorf("call sites: %v, want %v (variable callees aren't call sites; qualified names keep their last segment)", sites, want)
	}
}
