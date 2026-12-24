package resolve

import "testing"

// PHPDoc reads `Closure(): A|B` as a closure or a B, so a closure returning a
// compound type is written with that type in parentheses, and reads back as
// the same type.
func TestClosureReturningACompoundTypeReadsBack(t *testing.T) {
	a, b := ResolvedType{FQN: "A"}, ResolvedType{FQN: "B"}
	cases := []struct {
		ret  ResolvedType
		want string
	}{
		{MakeUnion([]ResolvedType{a, b}, false), "Closure(): (A|B)"},
		{MakeUnion([]ResolvedType{a, b}, true), "Closure(): (A|B|null)"},
		{makeIntersection([]ResolvedType{a, b}, false), "Closure(): (A&B)"},
		{ResolvedType{FQN: "A", Nullable: true}, "Closure(): ?A"},
		{a, "Closure(): A"},
	}
	for _, tc := range cases {
		rt := ResolvedType{FQN: "Closure", Callable: &CallableType{Return: &tc.ret}}
		got := rt.FullString()
		if got != tc.want {
			t.Errorf("FullString() = %q, want %q", got, tc.want)
		}
		if back := ParseGenericType(got); back.Callable == nil || back.FullString() != tc.want {
			t.Errorf("%q reads back as %q", got, back.FullString())
		}
	}
}

// `\Closure(…)` is PHP's class wherever it's written; `Closure(…)` is the
// namespace's own when it declares one.
func TestTypedClosureNameInANamespaceWithItsOwn(t *testing.T) {
	r, file, _ := setupBoxResolver(t, `<?php
namespace App;
class Closure {}
class Foo {}
`)
	for doc, want := range map[string]string{
		`\Closure(int): Foo`: `Closure(int): App\Foo`,
		`Closure(int): Foo`:  `App\Closure(int): App\Foo`,
	} {
		if got := r.resolveDocType(doc, file).FullString(); got != want {
			t.Errorf("%s = %q, want %q", doc, got, want)
		}
	}
}
