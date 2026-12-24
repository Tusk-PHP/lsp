package checks

import (
	"strings"
	"testing"
)

// A closure with a signature is an instance of PHP's Closure, so its members
// are that class's; a callable may be a string, an array or any invokable
// object.
func TestUnknownMemberOnATypedClosure(t *testing.T) {
	decl := `<?php
namespace App;
class Foo { public function fooOnly(): void {} }
class Closure { public function own(): void {} }
`
	unknown := []string{"Unknown member 'fooOnly' on 'Closure'"}
	cases := []struct {
		name string
		typ  string
		use  string
		want []string
	}{
		{"member of what it returns", `Closure(): App\Foo`, `$v->fooOnly();`, unknown},
		{"leading backslash", `\Closure(int): App\Foo`, `$v->fooOnly();`, unknown},
		{"no return type", `Closure(int)`, `$v->fooOnly();`, unknown},
		{"templates", `Closure<T>(T): T`, `$v->fooOnly();`, unknown},
		{"property", `Closure(): App\Foo`, `$v->fooOnly;`, unknown},
		{"static call", `Closure(): App\Foo`, `$v::fooOnly();`, unknown},
		{"nullable", `?Closure(): App\Foo`, `$v?->fooOnly();`, unknown},
		{"or null", `(Closure(): App\Foo)|null`, `$v->fooOnly();`, unknown},
		{"with a plain Closure", `(Closure(): App\Foo)|Closure`, `$v->fooOnly();`, unknown},
		{"returning a union", `Closure(): (App\Foo|int)`, `$v->fooOnly();`, unknown},
		{"its own members", `Closure(): App\Foo`, `$v->call($o); $v->bindTo($o); $v->__invoke(1); $v::bind($v, $o); $v->bind($v, $o); $v::fromCallable('f');`, nil},
		{"guarded", `Closure(): App\Foo`, `if (method_exists($v, 'fooOnly')) { $v->fooOnly(); }`, nil},
		{"union whose other part has it", `(Closure(): int)|App\Foo`, `$v->fooOnly();`, nil},
		{"intersection whose other part has it", `(Closure(): int)&App\Foo`, `$v->fooOnly();`, nil},
		{"union with an unknown class", `(Closure(): int)|App\Gone`, `$v->fooOnly();`, nil},
		{"union with a callable", `(Closure(): int)|callable`, `$v->fooOnly();`, nil},
		{"union, on neither", `(Closure(): int)|App\Foo`, `$v->gone();`, []string{"Unknown member 'gone' on 'Closure|Foo'"}},
		{"callable", `callable`, `$v->fooOnly();`, nil},
		{"callable with a signature", `callable(int): App\Foo`, `$v->fooOnly();`, nil},
		{"project's own Closure", `App\Closure(int): App\Foo`, `$v->fooOnly();`, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			source := "<?php\nnamespace App\\Http;\n" + tc.use + "\n"
			got := unknownMemberMessages(checkUnknownMembers(t, map[string]string{"$v": tc.typ}, decl, source))
			if strings.Join(got, ",") != strings.Join(tc.want, ",") {
				t.Errorf("type %q: got %v, want %v", tc.typ, got, tc.want)
			}
		})
	}
}
