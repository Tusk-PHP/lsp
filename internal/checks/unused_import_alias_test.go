package checks

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/parser/token"
)

// A class only a type alias names is used, with a `=` in the alias or not.
func TestImportUsedOnlyInATypeAliasIsUsed(t *testing.T) {
	const src = `<?php
namespace App;
use Lib\Box;
use Lib\Bag;
use Lib\Nope;
/**
 * @phpstan-type Key = Box|int
 * @phpstan-type Value Bag|int
 */
class Item {}
`
	findings := (&UnusedImportsRule{}).Check(parser.ParseFile(src, token.Latest), src, nil)
	if len(findings) != 1 || findings[0].StartLine != 4 {
		t.Errorf("got %+v, want only Lib\\Nope unused", findings)
	}
}
