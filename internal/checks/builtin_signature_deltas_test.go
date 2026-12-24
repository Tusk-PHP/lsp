package checks

import (
	"slices"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/rule"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/token"
)

// signatureDeltaFindings runs builtin-unavailable, with signature deltas on
// unless off, and the rules that judge the same calls.
func signatureDeltaFindings(src, version string, off bool) []Finding {
	idx := symbols.NewIndex()
	idx.RegisterBuiltinsForProfile(symbols.BuiltinProfile{PHPVersion: version})
	idx.IndexFile("file:///t.php", src)
	idx.MarkReady()
	file := parser.ParseFile(src, token.Latest)
	types := resolve.NewEngine(idx).DiagnosticType
	shared := &Shared{}
	return CheckFile(file, src, idx, []Rule{
		&BuiltinUnavailableRule{PHPVersion: version, SignatureDeltas: !off, TypeResolver: types, Shared: shared},
		&UnknownMemberRule{TypeResolver: types, Shared: shared},
		&ArgumentCountRule{TypeResolver: types, Shared: shared},
		&UnknownNamedArgumentRule{TypeResolver: types, Shared: shared},
	})
}

func messagesOf(findings []Finding) []string {
	var out []string
	for _, f := range findings {
		out = append(out, string(f.Code)+": "+f.Message)
	}
	return out
}

func TestSignatureDeltasReportACallOnlyANewerVersionTakes(t *testing.T) {
	cases := []struct{ name, src, version, want string }{
		{"instance method", "<?php\nfunction f(\\mysqli_stmt $s) { $s->execute([1]); }\n", "8.0",
			"builtin-unavailable: Calling 'mysqli_stmt::execute' with 1 argument requires PHP >= 8.1"},
		{"nullsafe call", "<?php\nfunction f(?\\mysqli_stmt $s) { $s?->execute([1]); }\n", "8.0",
			"builtin-unavailable: Calling 'mysqli_stmt::execute' with 1 argument requires PHP >= 8.1"},
		{"named argument", "<?php\nfunction f(\\mysqli_stmt $s) { $s->execute(params: [1]); }\n", "8.0",
			"builtin-unavailable: Calling 'mysqli_stmt::execute' with argument 'params' requires PHP >= 8.1"},
		{"positional and named", "<?php\nfunction f(\\SplFileObject $f) { $f->fputcsv([1], separator: ';', eol: 'x'); }\n", "8.0",
			"builtin-unavailable: Calling 'SplFileObject::fputcsv' with argument 'eol' requires PHP >= 8.1"},
		{"constructor", "<?php\nnew \\DOMXPath(new \\DOMDocument(), false);\n", "7.4",
			"builtin-unavailable: Calling 'DOMXPath::__construct' with 2 arguments requires PHP >= 8.0"},
		{"parent call", "<?php\nclass Csv extends \\SplFileObject { function put($r) { return parent::fputcsv($r, ',', '\"', '', 'x'); } }\n", "8.0",
			"builtin-unavailable: Calling 'SplFileObject::fputcsv' with 5 arguments requires PHP >= 8.1"},
		{"inherited by a project class", "<?php\nclass Stmt extends \\mysqli_stmt {}\nfunction f(Stmt $s) { $s->execute([1]); }\n", "8.0",
			"builtin-unavailable: Calling 'mysqli_stmt::execute' with 1 argument requires PHP >= 8.1"},
	}
	for _, c := range cases {
		if got := messagesOf(signatureDeltaFindings(c.src, c.version, false)); !slices.Equal(got, []string{c.want}) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
		if got := signatureDeltaFindings(c.src, c.version, true); len(got) != 0 {
			t.Errorf("%s: off by default, got %+v", c.name, got)
		}
	}
}

func TestSignatureDeltaIsAWarningOnTheMethodName(t *testing.T) {
	got := signatureDeltaFindings("<?php\nfunction f(\\mysqli_stmt $s) { $s->execute([1]); }\n", "8.0", false)
	if len(got) != 1 || got[0].Severity != rule.SeverityWarning || got[0].StartLine != 1 || got[0].StartCol != 34 || got[0].EndCol != 41 {
		t.Errorf("the finding spans `execute`: %+v", got)
	}
}

func TestSignatureDeltasStayQuiet(t *testing.T) {
	cases := []struct{ name, src, version string }{
		{"the project's version takes it", "<?php\nfunction f(\\mysqli_stmt $s) { $s->execute([1]); }\n", "8.1"},
		{"no argument", "<?php\nfunction f(\\mysqli_stmt $s) { $s->execute(); }\n", "8.0"},
		{"no version takes it", "<?php\nfunction f(\\mysqli_stmt $s) { $s->execute([1], 2); }\n", "8.0"},
		{"unpacked arguments", "<?php\nfunction f(\\mysqli_stmt $s, array $a) { $s->execute(...$a); }\n", "8.0"},
		{"first-class callable", "<?php\nfunction f(\\mysqli_stmt $s) { return $s->execute(...); }\n", "8.0"},
		{"partial application", "<?php\nfunction f(\\mysqli_stmt $s) { return $s->execute(?); }\n", "8.0"},
		{"unknown receiver", "<?php\nfunction f($s) { $s->execute([1]); }\n", "8.0"},
		{"receiver of two types", "<?php\nfunction f(\\mysqli_stmt|\\PDOStatement $s) { $s->execute([1]); }\n", "8.0"},
		{"another class's method of that name", "<?php\nfunction f(\\PDOStatement $s) { $s->execute([1]); }\n", "8.0"},
		{"variadic in PHP 8", "<?php\nfunction f(\\ReflectionClass $c) { $c->newInstance(1, 2, 3); }\n", "7.4"},
		{"overridden in a subclass", "<?php\nclass Stmt extends \\mysqli_stmt { public function execute(?array $params = null): bool { return true; } }\nfunction f(Stmt $s) { $s->execute([1]); }\n", "8.0"},
		{"behind a version check", "<?php\nfunction f(\\mysqli_stmt $s) { if (\\PHP_VERSION_ID >= 80100) { $s->execute([1]); } }\n", "8.0"},
		{"after an early return", "<?php\nfunction f(\\mysqli_stmt $s) { if (version_compare(phpversion(), '8.1', '<')) { return; } $s->execute([1]); }\n", "8.0"},
		{"a function", "<?php\nfunction execute() {}\nexecute(1);\n", "8.0"},
	}
	for _, c := range cases {
		if got := messagesOf(signatureDeltaFindings(c.src, c.version, false)); c.name != "a function" && len(got) != 0 {
			t.Errorf("%s: got %q", c.name, got)
		} else if slices.ContainsFunc(got, func(m string) bool { return m[:7] == "builtin" }) {
			t.Errorf("%s: got %q", c.name, got)
		}
	}
}

// method_exists() says nothing about the arguments a method takes, and the
// method exists in every version.
func TestSignatureDeltasIgnoreAMethodExistsCheck(t *testing.T) {
	src := "<?php\nfunction f(\\mysqli_stmt $s) { if (method_exists($s, 'execute')) { $s->execute([1]); } }\n"
	if got := signatureDeltaFindings(src, "8.0", false); len(got) != 1 {
		t.Errorf("got %q", messagesOf(got))
	}
}

func TestSignatureDeltasLeaveAWholeNewMethodToUnknownMember(t *testing.T) {
	src := "<?php\n$d = \\DateTimeImmutable::createFromInterface(new \\DateTime());\n"
	for _, off := range []bool{true, false} {
		got := signatureDeltaFindings(src, "7.4", off)
		if len(got) != 1 || got[0].Code != rule.UnknownMember {
			t.Errorf("off=%v: the missing method is reported once: %q", off, messagesOf(got))
		}
	}
	if got := signatureDeltaFindings(src, "8.0", false); len(got) != 0 {
		t.Errorf("PHP 8.0 has it: %q", messagesOf(got))
	}
}
