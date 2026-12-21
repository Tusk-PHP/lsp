package parser

import (
	"slices"
	"testing"

	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

func TestForEachClassNameVisitsNamesPHPReadsAsClasses(t *testing.T) {
	src := `<?php
namespace App;

use Lib\Imported;

#[Attr]
class A extends Base implements One, Two
{
    use Shared;

    public function run(Param $p): ?Result
    {
        helper();
        echo LIMIT, Consts::X, Stat::$y;
        try { new Made(); } catch (Oops | Ouch $e) {}
        return $p instanceof \Full\Name ? Sub\Part::go() : null;
    }
}
`
	var got []string
	ForEachClassName(ParseTree(src, token.Latest), func(n *ast.Name) { got = append(got, n.Text(src)) })
	slices.Sort(got)
	want := []string{"Attr", "Base", "Consts", "Made", "One", "Oops", "Ouch", "Param", "Result", "Shared", "Stat", "Sub\\Part", "Two", "\\Full\\Name"}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("class names = %q, want %q", got, want)
	}
}
