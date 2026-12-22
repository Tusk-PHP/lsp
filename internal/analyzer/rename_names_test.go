package analyzer

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/parser"
	"github.com/Tusk-PHP/parser/token"
)

const renameNamesURI = "file:///names.php"

const renameNamesSource = `<?php
class Zebra {
    const STRIPES = 1;
    public int $age = 0;
    public function __construct(private int $weight) {}
    public function run(int $speed): int { $far = $speed * 2; return $far + $this->age + self::STRIPES; }
}
interface Animal {}
trait Hooved {}
enum Coat { case Plain; }
const HERD = 3;
function graze(Zebra $x) { return $x->run(1) + HERD; }
`

func TestRenameChecksTheNewNameForTheKindOfSymbol(t *testing.T) {
	const (
		class    = "Zebra {"
		method   = "run(int"
		constant = "STRIPES ="
		property = "$age ="
		promoted = "$weight)"
		param    = "$speed)"
		local    = "$far ="
		function = "graze("
		global   = "HERD ="
		enumCase = "Plain;"
	)
	all := []string{class, "Animal {", "Hooved {", "Coat {", method, constant, property, promoted, param, local, function, global, enumCase}
	variables := []string{property, promoted, param, local}
	plain := []string{class, method, constant, function, global, enumCase}

	for _, c := range []struct {
		newName string
		symbols []string
		valid   bool
	}{
		{"", all, false},
		{" ", all, false},
		{"two words", all, false},
		{" padded", all, false},
		{"padded ", all, false},
		{"line\nbreak", all, false},
		{"bad-name", all, false},
		{"123", all, false},
		{"1st", all, false},
		{"a.b", all, false},
		{"a::b", all, false},
		{`App\Name`, all, false},
		{"a/**/", all, false},
		{"private(set)", all, false},
		{"yield from", all, false},
		{"$", all, false},
		{"$$name", all, false},
		{"$1st", all, false},
		{"$bad-name", all, false},

		{"renamed", all, true},
		{"_renamed2", all, true},
		{"añadido", all, true},
		{"名前", all, true},
		{"enum", all, true},

		{"$renamed", variables, true},
		{"$名前", variables, true},
		{"$renamed", plain, false},

		// A keyword names a member or a variable, never a class or function.
		{"list", []string{method, constant, enumCase, property, param, local}, true},
		{"list", []string{class, "Animal {", "Hooved {", "Coat {", function, global}, false},
		{"MATCH", []string{method, constant, enumCase, property}, true},
		{"MATCH", []string{class, function, global}, false},
		{"class", []string{method, property, local}, true},
		{"Class", []string{constant, enumCase, class}, false},
		{"__halt_compiler", []string{method, constant, class, function}, false},

		{"string", []string{class, "Animal {", "Hooved {", "Coat {"}, false},
		{"Self", []string{class, "Animal {"}, false},
		{"mixed", []string{class}, false},
		{"string", []string{method, constant, function, property, local}, true},
		{"True", []string{global, class}, false},
		{"null", []string{method, constant, function, local}, true},

		{"this", []string{param, local, promoted}, false},
		{"$this", []string{param, local, promoted}, false},
		{"_GET", []string{param, local, promoted}, false},
		{"$GLOBALS", []string{param, local, promoted}, false},
		{"this", []string{method, class, function, property}, true},
	} {
		for _, symbol := range c.symbols {
			a, read := setupRenameAnalyzer(map[string]string{renameNamesURI: renameNamesSource})
			edit, err := a.Rename(t.Context(), renameNamesURI, renameNamesSource, positionOf(t, renameNamesSource, symbol), c.newName, read)
			switch {
			case c.valid && (err != nil || edit == nil || len(edit.Changes[renameNamesURI]) == 0):
				t.Errorf("%s to %q: got %v, %v, want edits", symbol, c.newName, edit, err)
			case !c.valid && (err == nil || edit != nil):
				t.Errorf("%s to %q: got %v, %v, want only an error", symbol, c.newName, edit, err)
			case !c.valid && c.newName != "" && !strings.Contains(err.Error(), strings.TrimPrefix(c.newName, "$")):
				t.Errorf("%s to %q: the error %q doesn't name it", symbol, c.newName, err)
			}
		}
	}
}

func TestRenameChecksKeywordsOfTheProjectsPHPVersion(t *testing.T) {
	for _, c := range []struct {
		newName string
		version token.Version
		valid   bool
	}{
		{"Match", token.PHP74, true},
		{"Match", token.PHP80, false},
		{"Mixed", token.PHP74, true},
		{"Mixed", token.PHP80, false},
		{"Never", token.PHP80, true},
		{"Never", token.PHP81, false},
	} {
		a, read := setupRenameAnalyzer(nil)
		a.index.ReplaceBuiltins(symbols.BuiltinProfile{PHPVersion: c.version.String(), Grammars: parser.OnlyGrammar(c.version)})
		source := "<?php\nclass Zebra {}\n"
		a.index.IndexFile(renameNamesURI, source)
		edit, err := a.Rename(t.Context(), renameNamesURI, source, positionOf(t, source, "Zebra"), c.newName, read)
		if (err == nil) != c.valid || (edit != nil) != c.valid {
			t.Errorf("%s in PHP %s: got %v, %v, want valid = %v", c.newName, c.version, edit, err, c.valid)
		}
	}
}

func TestRenameWithNothingToRenameHasNoNameError(t *testing.T) {
	a, read := setupRenameAnalyzer(map[string]string{renameNamesURI: renameNamesSource})
	for _, symbol := range []string{"return $far", "$this->age", "class Zebra"} {
		edit, err := a.Rename(t.Context(), renameNamesURI, renameNamesSource, positionOf(t, renameNamesSource, symbol), "bad-name", read)
		if edit != nil || err != nil {
			t.Errorf("on %q: got %v, %v, want neither", symbol, edit, err)
		}
	}
}
