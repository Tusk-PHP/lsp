package sourcectx

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func classResolver() *resolve.Resolver {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///other.php", "<?php\nnamespace Other;\nclass Box { function make() {} }\nfunction go() {}\n")
	idx.IndexFile("file:///app.php", "<?php\nnamespace App;\nclass Own {}\nclass Kid extends \\Top {}\nfunction run() {}\n")
	idx.IndexFile("file:///global.php", "<?php\nclass Top { static function make() {} }\nfunction top() {}\n")
	idx.IndexFile("file:///use.php", "<?php\nnamespace App;\nclass Uses { use T { hello as go; } const Top = 1; function hello() {} function go() {} }\n")
	return resolve.NewResolver(idx)
}

func TestStandaloneSymbolLooksWherePHPDoes(t *testing.T) {
	r := classResolver()
	for marked, want := range map[string]string{
		// Its own namespace block, and no other.
		"<?php\nnamespace App;\nnew B|ox();":                                     "",
		"<?php\nnamespace App;\nnew T|op();":                                     "",
		"<?php\nnamespace App;\nnew o|wn();":                                     `App\Own`,
		"<?php\nnamespace App;\nnew namespace\\O|wn();":                          `App\Own`,
		"<?php\nnamespace App;\nnew \\T|op();":                                   "Top",
		"<?php\nnamespace App;\nnew Other\\B|ox();":                              "",
		"<?php\nnamespace App;\nnew \\Other\\B|ox();":                            `Other\Box`,
		"<?php\nnew B|ox();":                                                     "",
		"<?php\nnew T|op();":                                                     "Top",
		"<?php\nnew Other\\B|ox();":                                              `Other\Box`,
		"<?php\nnamespace App {}\nnamespace Other { new B|ox(); }":               `Other\Box`,
		"<?php\nnamespace Other {}\nnamespace App { new B|ox(); }":               "",
		"<?php\nnamespace App;\nclass A extends B|ox {}":                         "",
		"<?php\nnamespace App;\nclass A implements T|op {}":                      "",
		"<?php\nnamespace App;\nclass A { use B|ox; }":                           "",
		"<?php\nnamespace App;\nfunction f(?B|ox $b): Own {}":                    "",
		"<?php\nnamespace App;\nfunction f(?Box $b): O|wn {}":                    `App\Own`,
		"<?php\nnamespace App;\n#[B|ox]\nclass A {}":                             "",
		"<?php\nnamespace App;\ntry {} catch (B|ox $e) {}":                       "",
		"<?php\nnamespace App;\n$a instanceof B|ox;":                             "",
		"<?php\nnamespace App;\nB|ox::make();":                                   "",
		"<?php\nnamespace Other;\nclass B|ox {}":                                 `Other\Box`,
		"<?php\nnamespace App;\nclass B|ox {}":                                   "",
		"<?php\nnamespace Other;\nfunction &g|o() {}":                            `Other\go`,
		"<?php\nnamespace App;\nfunction g|o() {}":                               "",
		"<?php\nnamespace App;\nclass A { function f() { function r|un() {} } }": `App\run`,
		// An import names exactly what it says, whatever its kind.
		"<?php\nnamespace App;\nuse Other\\B|ox;":                      `Other\Box`,
		"<?php\nnamespace App;\nuse Nope\\B|ox;":                       "",
		"<?php\nnamespace App;\nuse Other\\Box as M|ine;":              `Other\Box`,
		"<?php\nnamespace App;\nuse Nope\\Thing as B|ox;":              "",
		"<?php\nnamespace App;\nuse Other\\{B|ox, Z};":                 `Other\Box`,
		"<?php\nnamespace App;\nuse Nope\\{B|ox, Z};":                  "",
		"<?php\nnamespace App;\nuse Other\\B|ox\\{Z};":                 "",
		"<?php\nnamespace App;\nuse Other\\Box;\nnew B|ox();":          `Other\Box`,
		"<?php\nnamespace App;\nuse Nope\\Box;\nnew B|ox();":           "",
		"<?php\nnamespace App;\nuse function Other\\Box;\nnew B|ox();": "",
		"<?php\nnamespace App;\nuse function Other\\g|o;":              `Other\go`,
		"<?php\nnamespace App;\nuse function Other\\G|O;":              `Other\go`,
		"<?php\nnamespace App;\nuse function Nope\\g|o;":               "",
		"<?php\nnamespace App;\nuse function Other\\B|ox;":             "",
		"<?php\nnamespace App;\nuse function Other\\go as l|eave;":     `Other\go`,
		"<?php\nnamespace App;\nuse function Other\\{g|o};":            `Other\go`,
		"<?php\nnamespace App;\nuse Other\\{function g|o};":            `Other\go`,
		"<?php\nnamespace App;\nuse T|op;":                             "Top",
		// The keywords of an import name nothing.
		"<?php\nnamespace App;\nuse Other\\Box a|s Mine;":          "",
		"<?php\nnamespace App;\nuse Other\\Box as| Mine;":          "",
		"<?php\nnamespace App;\nuse Other\\Box as |Mine;":          `Other\Box`,
		"<?php\nnamespace App;\nuse Other\\{Box a|s Mine};":        "",
		"<?php\nnamespace App;\nuse function Other\\go a|s leave;": "",
		"<?php\nnamespace App;\nuse Other\\{func|tion go};":        "",
		// Names that are no class's or function's.
		"<?php\nnamespace Other\\B|ox;":                                 "",
		"<?php\nnamespace Other;\nf(B|ox: 1);":                          "",
		"<?php\nnamespace Other;\nb|ox: goto b;":                        "",
		"<?php\nnamespace Other;\ngoto b|ox;":                           "",
		"<?php\nnamespace App;\nclass Uses { use T { hel|lo as go; } }": `App\Uses::hello`,
		"<?php\nnamespace App;\nclass Uses { use T { hello as g|o; } }": `App\Uses::go`,
		"<?php\nnamespace App;\nclass Uses { const T|op = 1; }":         `App\Uses::Top`,
		"<?php\nnamespace App;\nclass Uses { const B|ox = 1; }":         "",
		// A type of a PHPDoc tag is read as a type of the code is.
		"<?php\nnamespace App;\n/** @param B|ox $b */\nfunction f($b) {}":                      "",
		"<?php\nnamespace App;\n/** @param T|op $b */\nfunction f($b) {}":                      "",
		"<?php\nnamespace App;\n/** @param array<int, \\Other\\B|ox> $b */\nfunction f($b) {}": `Other\Box`,
		"<?php\nnamespace App;\nuse Other\\Box;\n/** @return B|ox[] */\nfunction f() {}":       `Other\Box`,
		// Other text names what the code beside it would, or a full name.
		"<?php\nnamespace App;\n// see O|wn":           `App\Own`,
		"<?php\nnamespace App;\n// see Other\\B|ox":    `Other\Box`,
		"<?php\nnamespace App;\n// see T|op":           "Top",
		"<?php\nnamespace App;\n// see B|ox":           "",
		"<?php\nnamespace App;\n/** See the B|ox. */":  "",
		"<?php\nnamespace App;\n$c = 'Other\\B|ox';":   `Other\Box`,
		"<?php\nnamespace App;\n$c = 'B|ox';":          "",
		"<?php\nnamespace App;\n$c = 'O|wn';":          "",
		"<?php\nnamespace App;\n$c = \"Other\\B|ox\";": `Other\Box`,
		// PHP reads \\\\ in a string as one separator.
		"<?php\nnamespace App;\n$c = 'Other\\\\B|ox';":        `Other\Box`,
		"<?php\nnamespace App;\n$c = 'Oth|er\\\\Box';":        `Other\Box`,
		"<?php\nnamespace App;\n$c = '\\\\Other\\\\B|ox';":    `Other\Box`,
		"<?php\nnamespace App;\n$c = \"Other\\\\B|ox\";":      `Other\Box`,
		"<?php\nnamespace App;\n$c = <<<A\nOther\\\\B|ox\nA;": `Other\Box`,
		"<?php\nnamespace App;\n$c = 'Nope\\\\B|ox';":         "",
		"<?php\nnamespace App;\n// see Other\\\\B|ox":         "",
	} {
		if got := fqnOf(nameAtMark(t, marked).StandaloneSymbol(r)); got != want {
			t.Errorf("%q: StandaloneSymbol = %q, want %q", marked, got, want)
		}
	}
}

func TestMentionedSymbolGuessesOnlyInText(t *testing.T) {
	r := classResolver()
	for marked, want := range map[string]string{
		"<?php\nnamespace App;\n// see B|ox":                                      `Other\Box`,
		"<?php\nnamespace App;\n// see B|ox::make":                                `Other\Box`,
		"<?php\nnamespace App;\n# B|ox":                                           `Other\Box`,
		"<?php\nnamespace App;\n/** See the B|ox. */":                             `Other\Box`,
		"<?php\nnamespace App;\n/** {@see B|ox} */":                               `Other\Box`,
		"<?php\nnamespace App;\n$c = 'B|ox';":                                     `Other\Box`,
		"<?php\nnamespace App;\n$c = \"a B|ox\";":                                 `Other\Box`,
		"<?php\nnamespace App;\n$c = 'O|wn';":                                     `App\Own`,
		"<p>B|ox</p>\n<?php\nnew Box();":                                          `Other\Box`,
		"<?php\nnamespace App;\n// see O|wn":                                      `App\Own`,
		"<?php\nnamespace App;\nnew B|ox();":                                      "",
		"<?php\nnamespace App;\n$c = \"{$a(new B|ox)}\";":                         "",
		"<?php\nnamespace App;\nuse function Nope\\g|o;":                          "",
		"<?php\nnamespace App;\nf(B|ox: 1);":                                      "",
		"<?php\nnamespace App;\n/** @param B|ox $b */\nfunction f($b) {}":         "",
		"<?php\nnamespace App;\n/** @param Box $b the B|ox */\nfunction f($b) {}": `Other\Box`,
	} {
		if got := fqnOf(nameAtMark(t, marked).MentionedSymbol(r)); got != want {
			t.Errorf("%q: MentionedSymbol = %q, want %q", marked, got, want)
		}
	}
}

func TestReceiverTypeIsEmptyForAClassPHPWouldNotFind(t *testing.T) {
	r := classResolver()
	for marked, want := range map[string]string{
		"<?php\nnamespace App;\nBox::m|ake();":                                                 "",
		"<?php\nnamespace App;\nTop::m|ake();":                                                 "",
		"<?php\nnamespace App;\nBox::M|AKE;":                                                   "",
		"<?php\nnamespace App;\nBox::$m|ake;":                                                  "",
		"<?php\nnamespace App;\n\\Top::m|ake();":                                               "Top",
		"<?php\nTop::m|ake();":                                                                 "Top",
		"<?php\nnamespace App;\nuse Other\\Box;\nBox::m|ake();":                                `Other\Box`,
		"<?php\nnamespace App;\nclass Own { function f() { self::m|ake(); } }":                 `App\Own`,
		"<?php\nnamespace App;\nclass Own { function f() { STATIC::m|ake(); } }":               `App\Own`,
		"<?php\nnamespace App;\nclass Kid extends \\Top { function f() { parent::m|ake(); } }": "Top",
		"<?php\nnamespace App;\n$a = new Own;\n$a->m|ake();":                                   `App\Own`,
		"<?php\nnamespace App;\n$a = new Own;\n$a::m|ake();":                                   `App\Own`,
	} {
		before, after, _ := strings.Cut(marked, "|")
		if got := nameAtMark(t, marked).ReceiverType(r, before+after).BaseFQN(); got != want {
			t.Errorf("%q: ReceiverType = %q, want %q", marked, got, want)
		}
	}
}

func TestNamesClass(t *testing.T) {
	for marked, want := range map[string]bool{
		"<?php\nnew B|ox;":                   true,
		"<?php\n/** @var B|ox $b */":         true,
		"<?php\n// B|ox":                     false,
		"<?php\nclass A { const B|ox = 1; }": false,
	} {
		if got := nameAtMark(t, marked).NamesClass(); got != want {
			t.Errorf("%q: NamesClass = %v, want %v", marked, got, want)
		}
	}
}

func TestStandaloneSymbolInAnEmptyFile(t *testing.T) {
	if sym := nameAtMark(t, "|").StandaloneSymbol(classResolver()); sym != nil {
		t.Errorf("StandaloneSymbol = %+v, want nothing", sym)
	}
}
