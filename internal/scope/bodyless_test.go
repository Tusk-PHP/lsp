package scope

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// A method without a body has its header for its scope, as one with a body
// has it and the body.
func TestScopeOfAMethodWithoutABody(t *testing.T) {
	doc := Collect("<?php\ninterface Shape {\n    public function scale(float $by, $times = [1]): void;\n    const X = 1;\n}\n")
	var method *Scope
	for _, s := range doc.Scopes {
		if s.Name == "scale" {
			method = s
		}
	}
	if method == nil || method.Kind != ScopeMethod {
		t.Fatalf("scale's scope = %+v", method)
	}
	at := func(line, char int) textpos.Position { return textpos.Position{Line: line, Character: char} }
	if want := (textpos.Range{Start: at(2, 11), End: at(2, 50)}); method.Range != want {
		t.Errorf("range = %+v, want %+v", method.Range, want)
	}
	if got := doc.ScopeAt(at(2, 33)); got != method {
		t.Errorf("on the parameter: %+v, want the method's", got)
	}
	if got := doc.ScopeAt(at(3, 8)); got == method {
		t.Error("the next member is in the method's scope")
	}
}
