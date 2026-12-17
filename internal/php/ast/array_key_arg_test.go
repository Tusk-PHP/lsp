package ast_test

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/php/ast"
	"github.com/Tusk-PHP/lsp/internal/php/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
)

func TestArrayKeyArgAt(t *testing.T) {
	for _, tc := range []struct {
		src     string
		ok      bool
		index   int
		partial string
		value   ast.ArgValue
	}{
		{`$b->add('name', T::class, ['lab|']);`, true, 2, "lab", ast.ArgString},
		{`$b->add('name', T::class, ['label' => 'x', 'req|']);`, true, 2, "req", ast.ArgString},
		{`$b->add('name', T::class, ['lab|el' => 'x']);`, true, 2, "lab", ast.ArgString},
		{`$b->add('name', T::class, ['label' => 'x', |]);`, true, 2, "", ast.ArgEmpty},
		{`$b->add('name', T::class, [|]);`, true, 2, "", ast.ArgEmpty},
		{`$b->add('name', T::class, ['label' => 'x|']);`, false, 0, "", 0},
		{`$b->add('name', T::class, ['attr' => ['cl|']]);`, false, 0, "", 0},
		{`$b->add('name', T::class, [Foo|]);`, false, 0, "", 0},
		{`$b->add('na|me', T::class);`, false, 0, "", 0},
		{`$b->add('name', T::class, ['label' => $t->trans('x|')]);`, false, 0, "", 0},
	} {
		at := strings.Index(tc.src, "|")
		src := "<?php\n" + tc.src[:at] + tc.src[at+1:]
		off := uint32(len("<?php\n") + at)
		tree := parser.Parse(src, token.Latest)
		arg, ok := ast.ArrayKeyArgAt(tree, src, off)
		if ok != tc.ok {
			t.Errorf("%s: ok = %v", tc.src, ok)
			continue
		}
		if ok && (arg.Index != tc.index || arg.Partial != tc.partial || arg.Value != tc.value || !arg.ArrayKey || arg.Method != "add") {
			t.Errorf("%s: got %+v", tc.src, arg)
		}
	}
}
