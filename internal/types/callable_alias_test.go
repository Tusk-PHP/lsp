package types

import "testing"

// An alias for a compound type, expanded as what a callable returns, keeps
// parentheses: `Closure(): A|B` would read as a closure or a B.
func TestExpandAliasesInACallableReturn(t *testing.T) {
	aliases := map[string]*Type{"Either": Parse("A|B"), "Both": Parse("A&B"), "One": Parse("A")}
	for doc, want := range map[string]string{
		"Closure(): Either":            "Closure(): (A | B)",
		"callable(int): Both":          "callable(int): (A & B)",
		"Closure(): One":               "Closure(): A",
		"Closure(Either): void":        "Closure(A | B): void",
		"Closure(): Closure(): Either": "Closure(): Closure(): (A | B)",
	} {
		got := ExpandAliases(Parse(doc), aliases)
		if got.String() != want {
			t.Errorf("%s = %q, want %q", doc, got, want)
		}
		if back := ParseTypeExpr(got.String()); back.Kind != TypeKindCallable {
			t.Errorf("%s reads back as kind %v", got, back.Kind)
		}
	}
}
