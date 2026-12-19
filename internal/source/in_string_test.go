package sourcectx

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/php/lexer"
	phpparser "github.com/Tusk-PHP/lsp/internal/php/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
)

// scanInString is inString as it was before it learned to start at the
// cursor's token: one pass over every token from the start of the file.
func scanInString(tokens []lexer.Token, offset uint32) bool {
	var open uint32
	inQuotes := false
	for _, t := range tokens {
		if t.Start > offset {
			break
		}
		if inQuotes && t.Kind == token.Variable && offset < t.End {
			return false
		}
		switch t.Kind {
		case token.ConstantString:
			if t.Start < offset && offset < t.End {
				return true
			}
		case token.EncapsedAndWhitespace:
			if t.Start <= offset && offset < t.End {
				return true
			}
		case token.StartHeredoc:
			inQuotes, open = true, t.End
		case token.EndHeredoc:
			if inQuotes && open <= offset && offset <= t.Start {
				return true
			}
			inQuotes = false
		case token.DoubleQuote, token.Backtick:
			if inQuotes {
				if open <= offset && offset <= t.Start {
					return true
				}
				inQuotes = false
				continue
			}
			inQuotes, open = true, t.End
		}
	}
	return inQuotes && open <= offset
}

// TestInStringMatchesScan checks every offset of sources with each kind of
// string against the scan from the start of the file.
func TestInStringMatchesScan(t *testing.T) {
	sources := []string{
		`<?php $a = 'one' . "two $b {$c->d} ${e} $f[0] $g->h" . ` + "`ls $dir`" + `;`,
		"<?php\n$x = <<<EOT\nbody $name {$obj->prop}\n  more\nEOT;\n$y = <<<'NOW'\nraw $not\nNOW;\necho \"\";\n",
		`<?php $s = "{$a["key"]} and {$b['k']}"; $t = '';  $u = "";`,
		`<?php echo "unterminated $x`,
		"<?php echo <<<EOT\nopen heredoc $y",
		`<?php ?>html "not a string" <?php $z = "$q";`,
		`<?php fn ($x) => "$x" . $user->name; class A { function f() { return "a{$this->b}c"; } }`,
		``,
	}
	for _, src := range sources {
		doc := NewDocument("file:///s.php", src, phpparser.OnlyGrammar(token.Latest))
		tokens := doc.Tokens()
		for off := 0; off <= len(src)+1; off++ {
			if got, want := doc.inString(uint32(off)), scanInString(tokens, uint32(off)); got != want {
				t.Errorf("%q at %d: inString = %v, scan = %v", src, off, got, want)
			}
		}
	}
}
