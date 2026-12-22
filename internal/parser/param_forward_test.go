package parser

import (
	"fmt"
	"testing"

	"github.com/Tusk-PHP/parser/token"
)

func forwardText(f *ParamForward) string {
	if f == nil {
		return ""
	}
	out := f.Class
	for _, s := range f.Steps {
		out += "." + s.Name
		if s.Property {
			out += "?"
		}
	}
	out += fmt.Sprintf("#%d", f.Param)
	if f.Nullable {
		out += " null"
	}
	if f.Default != "" {
		out += " = " + f.Default
	}
	if f.DefaultClass {
		out += "::class"
	}
	return out
}

// A method is read as handing a parameter on only when every return gives
// what the same call gives for it, unchanged, or null.
func TestParamForward(t *testing.T) {
	for method, want := range map[string]string{
		`f($id) { return $this->app->make($id); }`:                                           "$this.app?.make#0",
		`f($n, string $id, array $p = []): object { return $this->app->make($id, $p); }`:     "$this.app?.make#1",
		`f($id): mixed { return app($id); }`:                                                 ".app#0",
		`f(string|int $id): ?object { return \app()->make($id); }`:                           `.\app.make#0`,
		`f($id) { return Container::getInstance()->make($id); }`:                             "Container.getInstance.make#0",
		`f($id) { return static::$app->get($id); }`:                                          "static.app?.get#0",
		`f($id) { return $this->app?->get($id); }`:                                           "$this.app?.get#0 null",
		`f($id) { return $this?->app()->get($id); }`:                                         "$this.app.get#0 null",
		`f($id) { return self::make($id); }`:                                                 "self.make#0",
		`f($id) { if (!$id) { return null; } return app($id); }`:                             ".app#0 null",
		`f($id) { if (!$id) { return; } return app($id); }`:                                  ".app#0 null",
		`f($id) { if ($id) { return app($id); } return \NULL; }`:                             ".app#0 null",
		`f($id) { return $this->has($id) ? $this->get($id) : null; }`:                        "$this.get#0 null",
		`f($id) { try { return app($id); } catch (E $e) { return APP($id, []); } }`:          "",
		`f($id) { try { return app($id); } catch (E $e) { return app($id, []); } }`:          ".app#0",
		`f($id = 'mailer') { return app($id); }`:                                             ".app#0 = mailer",
		`f($id = Foo::class) { return app($id); }`:                                           ".app#0 = Foo::class",
		`f($id = Foo::BAR) { return app($id); }`:                                             ".app#0",
		`f($id = null) { return app($id); }`:                                                 ".app#0",
		`f($id) { $this->seen[$id] = true; $x = fn () => $id; return app($id); }`:            ".app#0",
		`f($id) { $x = function () use ($id) { return 1; }; return app($id); }`:              ".app#0",
		`f($id) { $x = new class { function g() { return 1; } }; return app($id); }`:         ".app#0",
		`f($id) { function g() { return 1; } return app($id); }`:                             ".app#0",
		`f($id) { [, $x['a']] = $this->parts(); $i = 0; $i++; --$i; -$i; return app($id); }`: ".app#0",

		// Not only the parameter's call.
		`f($id);`:                                    "",
		`f() { return app('x'); }`:                   "",
		`f($id) { }`:                                 "",
		`f($id) { return null; }`:                    "",
		`f($id) { return FOO; }`:                     "",
		`f($id) { return $id; }`:                     "",
		`f($id) { return app(); }`:                   "",
		`f($id) { return app(...); }`:                "",
		`f($id) { return app(?); }`:                  "",
		`f($id) { return app("x.$id"); }`:            "",
		`f($id) { return app($other); }`:             "",
		`f($id) { return app(...$id); }`:             "",
		`f($id) { return app(abstract: $id); }`:      "",
		`f($id) { return app($id)->boot(); }`:        "",
		`f($id) { return app($id) ?: null; }`:        "",
		`f($id) { return $a ? app($id) : new $id; }`: "",
		`f($id) { if ($a) { return app($id); } return $this->app->make($id); }`: "",
		`f($a, $b) { if ($a) { return app($a); } return app($b); }`:             "",
		`f($id) { return $this->app('x')->make($id); }`:                         "",
		`f($id) { return $container->get($id); }`:                               "",
		`f($id) { return $this->{$name}($id); }`:                                "",
		`f($id) { return $this->$name($id); }`:                                  "",
		`f($id) { return $this->{'a' . $b}($id); }`:                             "",
		`f($id) { return $call($id); }`:                                         "",
		`f($id) { return self::APP->make($id); }`:                               "",
		`f($id) { return FOO->make($id); }`:                                     "",
		`f($id) { return (new App)->make($id); }`:                               "",

		// The signature says enough, or the parameter can't name a service.
		`f($id): Mailer { return app($id); }`: "",
		`f($id): string { return app($id); }`: "",
		`&f($id) { return app($id); }`:        "",
		`f(int $id) { return app($id); }`:     "",
		`f(&$id) { return app($id); }`:        "",
		`f(...$id) { return app($id); }`:      "",

		// The parameter may have changed.
		`f($id) { $id = 'x'; return app($id); }`:                           "",
		`f($id) { $id .= 'x'; return app($id); }`:                          "",
		`f($id) { $id[0] = 'x'; return app($id); }`:                        "",
		`f($id) { [$a, [$id]] = $x; return app($id); }`:                    "",
		`f($id) { list('a' => $id) = $x; return app($id); }`:               "",
		`f($id) { $x = &$id; return app($id); }`:                           "",
		`f($id) { $$x = 1; return app($id); }`:                             "",
		`f($id) { $id++; return app($id); }`:                               "",
		`f($id) { --$id; return app($id); }`:                               "",
		`f($id) { foreach ($x as $id) {} return app($id); }`:               "",
		`f($id) { foreach ($x as $id => $y) {} return app($id); }`:         "",
		`f($id) { foreach ($x as [$a, [$id]]) {} return app($id); }`:       "",
		`f($id) { unset($id); return app($id); }`:                          "",
		`f($id) { global $id; return app($id); }`:                          "",
		`f($id) { static $id; return app($id); }`:                          "",
		`f($id) { try { $this->a(); } catch (E $id) {} return app($id); }`: "",
		`f($id) { $x = function () use (&$id) {}; return app($id); }`:      "",
		`f($id) { yield 1; return app($id); }`:                             "",
		`f($id) { yield from $x; return app($id); }`:                       "",
	} {
		file := ParseFile("<?php\nclass A {\n    public function "+method+"\n}\n", token.Latest)
		if len(file.Classes) != 1 || len(file.Classes[0].Methods) != 1 {
			t.Errorf("%s: not parsed", method)
			continue
		}
		if got := forwardText(file.Classes[0].Methods[0].Forward); got != want {
			t.Errorf("%s: forward = %q, want %q", method, got, want)
		}
	}
	file := ParseFile("<?php\nfunction service($id) { return app($id); }\n", token.Latest)
	if got := forwardText(file.Functions[0].Forward); got != ".app#0" {
		t.Errorf("a function's forward = %q", got)
	}
}
