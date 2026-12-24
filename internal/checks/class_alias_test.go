package checks

import (
	"slices"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/token"
)

func TestAClassAliasIsAKnownClass(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///yaml.php", "<?php\nnamespace Lib;\nclass Yaml {}\n")
	idx.IndexFile("file:///aliases.php", `<?php
class_alias('\Lib\Yaml', '\Core\Yaml');
class_alias($class, 'Core\Dynamic');
class_alias('Not\Indexed', 'Core\OfUnknown');
`)
	src := `<?php
namespace App;
use Core\Yaml;
use Core\Dynamic;
use Core\OfUnknown;
new Yaml();
class A extends Dynamic {}
function f($x) { return $x instanceof OfUnknown || $x instanceof \Core\Missing; }
`
	var got []string
	for _, f := range (&UnknownClassRule{}).Check(parser.ParseFile(src, token.Latest), src, idx) {
		got = append(got, f.Message)
	}
	if want := []string{`Unknown class 'Core\Missing'`}; !slices.Equal(got, want) {
		t.Errorf("findings = %v, want %v", got, want)
	}
}

func TestMembersOfAClassAliasAreItsClasss(t *testing.T) {
	const classes = `<?php
class Yaml { public $depth; function dump() {} }
class_alias('Yaml', 'Old');
class_alias('Gone', 'Lost');
if ($c) { class_alias('Yaml', 'Either'); } else { class_alias('Other', 'Either'); }
class Other {}
class Mine extends Old {}
`
	got := unknownMemberMessages(checkUnknownMembers(t, map[string]string{"$old": "Old", "$mine": "Mine", "$lost": "Lost", "$either": "Either"}, classes,
		"<?php\n$old->dump(); $old->nope(); $mine->dump(); $mine->nada(); $lost->any(); $either->dump();\n"))
	if want := []string{"Unknown member 'nope' on 'Yaml'", "Unknown member 'nada' on 'Mine'"}; !slices.Equal(got, want) {
		t.Errorf("only what the known class lacks is reported: %v, want %v", got, want)
	}
}
