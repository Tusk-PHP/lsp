package symbols

import (
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
)

func signatureText(params []ParamInfo, returnType string) string {
	var b strings.Builder
	b.WriteByte('(')
	for i, p := range params {
		if i > 0 {
			b.WriteString(", ")
		}
		if p.Type != nil {
			b.WriteString(p.Type.Text() + " ")
		}
		if p.IsReference {
			b.WriteByte('&')
		}
		if p.IsVariadic {
			b.WriteString("...")
		}
		b.WriteString(p.Name)
		if p.DefaultValue != "" {
			b.WriteString(" = " + p.DefaultValue)
		}
	}
	b.WriteByte(')')
	if returnType != "" {
		b.WriteString(": " + returnType)
	}
	return b.String()
}

func TestABuiltinMethodHasTheSignatureOfTheProjectsVersion(t *testing.T) {
	cases := []struct{ method, version, want string }{
		// Untyped before 8.1, so the oldest declared type stands in.
		{"DirectoryIterator::key", "7.4", "(): mixed"},
		{"DirectoryIterator::key", "8.0", "(): mixed"},
		{"DirectoryIterator::key", "8.1", "(): mixed"},
		{"DirectoryIterator::key", "8.5", "(): mixed"},
		{"DirectoryIterator::key", "8.6", "(): string|int"},
		// A parameter renamed in 8.0, then a narrower return type.
		{"mysqli_result::field_seek", "7.4", "(int $field_nr): bool"},
		{"mysqli_result::field_seek", "8.2", "(int $index): bool"},
		{"mysqli_result::field_seek", "8.3", "(int $index): true"},
		// A parameter added, and one whose type and default changed.
		{"mysqli_stmt::execute", "8.0", "(): bool"},
		{"mysqli_stmt::execute", "8.1", "(?array $params = NULL): bool"},
		{"SplFileObject::fputcsv", "7.4", `(array $fields, string $delimiter = ',', string $enclosure = '"', string $escape = '\\'): int|false`},
		{"SplFileObject::fputcsv", "8.0", `(array $fields, string $separator = ',', string $enclosure = '"', string $escape = '\\'): int|false`},
		{"SplFileObject::fwrite", "8.4", "(string $data, int $length = 0): int|false"},
		{"SplFileObject::fwrite", "8.5", "(string $data, ?int $length = NULL): int|false"},
		// 7.4 reflects no parameters for PDO::query(), which takes them; the
		// filter of getConstants() is really new in 8.0.
		{"PDO::query", "7.4", "(string $query, ?int $fetchMode = NULL, mixed ...$fetchModeArgs): PDOStatement|false"},
		// PHP 8.0 gave the name of 7.4's second parameter to the first.
		{"PDOStatement::bindValue", "7.4", "(string|int $paramno, mixed $param, int $type = PDO::PARAM_STR): bool"},
		{"PDOStatement::bindParam", "7.4", "(string|int $paramno, mixed &$param, int $type = PDO::PARAM_STR, int $maxlen = 0, mixed $driverdata = NULL): bool"},
		{"SQLite3Stmt::bindValue", "7.4", "(string|int $param_number, mixed $param, int $type = SQLITE3_TEXT): bool"},
		{"SQLite3Stmt::bindParam", "7.4", "(string|int $param_number, mixed &$param, int $type = SQLITE3_TEXT): bool"},
		{"mysqli::poll", "7.4", "(?array &$read, ?array &$write, ?array &$error, int $sec, int $usec = 0): int|false"},
		// PHP 8.0 named 7.4's default, 0, PDO::FETCH_DEFAULT.
		{"PDOStatement::fetch", "7.4", "(int $how = 0, int $orientation = PDO::FETCH_ORI_NEXT, int $offset = 0): mixed"},
		{"PDOStatement::fetch", "8.0", "(int $mode = PDO::FETCH_DEFAULT, int $cursorOrientation = PDO::FETCH_ORI_NEXT, int $cursorOffset = 0): mixed"},
		{"DOMXPath::__construct", "7.4", "(DOMDocument $doc)"},
		{"DOMXPath::__construct", "8.0", "(DOMDocument $document, bool $registerNodeNS = true)"},
	}
	for _, c := range cases {
		m := newIndexForPHP(c.version).Lookup(c.method)
		if m == nil {
			t.Errorf("%s isn't registered on PHP %s", c.method, c.version)
			continue
		}
		if got := signatureText(m.Params, m.ReturnType.Text()); got != c.want {
			t.Errorf("%s on PHP %s is %s, want %s", c.method, c.version, got, c.want)
		}
	}
}

func TestAStubKeepsItsMethodOverTheGeneratedSignatureLayers(t *testing.T) {
	for version, want := range map[string]string{"8.2": "DateTimeImmutable", "8.6": "DateTimeImmutable"} {
		m := newIndexForPHP(version).Lookup("DateTimeImmutable::modify")
		if m == nil || m.URI == builtinRegistryURI || m.ReturnType.Text() != want {
			t.Errorf("DateTimeImmutable::modify on PHP %s returns the stub's %s: %+v", version, want, m)
		}
	}
	for version, want := range map[string]string{"7.4": "mixed", "8.5": "mixed", "8.6": "SplFileInfo|static|string"} {
		m := newIndexForPHP(version).Lookup("DirectoryIterator::current")
		if m == nil || m.ReturnType.Text() != want || !strings.Contains(m.DocComment, "@return static") {
			t.Errorf("DirectoryIterator::current on PHP %s declares %s and is documented as static: %+v", version, want, m)
		}
	}
}

func TestChangingThePHPVersionSwapsBuiltinMethodSignatures(t *testing.T) {
	idx := newIndexForPHP("8.6")
	for _, c := range []struct{ version, want string }{{"8.4", "(): mixed"}, {"8.6", "(): string|int"}, {"7.4", "(): mixed"}} {
		idx.ReplaceBuiltins(BuiltinProfile{PHPVersion: c.version})
		m := idx.Lookup("DirectoryIterator::key")
		if m == nil || signatureText(m.Params, m.ReturnType.Text()) != c.want {
			t.Errorf("DirectoryIterator::key on PHP %s should be %s: %+v", c.version, c.want, m)
		}
	}
}

func TestEveryBuiltinMethodSignatureLayerIsUsed(t *testing.T) {
	if !slices.IsSortedFunc(generatedBuiltinMethodSignatures, func(a, b builtinMethodSignatures) int { return strings.Compare(a.Method, b.Method) }) {
		t.Error("the table is looked up by binary search, so it must be sorted")
	}
	members := map[string]*builtinMember{}
	for i := range generatedBuiltinClassLikes {
		c := &generatedBuiltinClassLikes[i]
		for j := range c.Members {
			members[c.Name+"::"+c.Members[j].Name] = &c.Members[j]
		}
	}
	for _, m := range generatedBuiltinMethodSignatures {
		newest := members[m.Method]
		if newest == nil || newest.Kind != KindMethod {
			t.Errorf("%s isn't a method of the class table", m.Method)
			continue
		}
		until := ""
		for i, layer := range m.Layers {
			if until != "" && compareBuiltinVersions(until, layer.Until) >= 0 {
				t.Errorf("%s: layers must be in version order: %s, %s", m.Method, until, layer.Until)
			}
			until = layer.Until
			next, nextReturn := newest.Params, newest.ReturnType
			if i+1 < len(m.Layers) {
				next, nextReturn = m.Layers[i+1].Params, m.Layers[i+1].ReturnType
			}
			if slices.Equal(layer.Params, next) && layer.ReturnType == nextReturn {
				t.Errorf("%s: nothing changed in %s", m.Method, layer.Until)
			}
		}
	}
}

func TestBuiltinMethodDocsNameTheParametersOfTheirVersion(t *testing.T) {
	for _, version := range []string{"7.4", "8.0", "8.1", "8.2", "8.3", "8.4", "8.5", "8.6"} {
		idx := newIndexForPHP(version)
		for _, c := range generatedBuiltinClassLikes {
			for _, m := range c.Members {
				sym := idx.Lookup(c.Name + "::" + m.Name)
				if sym == nil || sym.URI != builtinRegistryURI || sym.DocComment == "" {
					continue
				}
				for _, p := range parser.ParseDocBlock(sym.DocComment).Params {
					if !slices.ContainsFunc(sym.Params, func(own ParamInfo) bool { return own.Name == p.Name }) {
						t.Errorf("%s on PHP %s documents %s, which it doesn't take", sym.FQN, version, p.Name)
					}
				}
			}
		}
	}
}
