package laravel

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/scope"
)

func mayHaveTotal(t *testing.T, body string) bool {
	t.Helper()
	return builderMayHaveColumnAtMarker(t, body, "total", true)
}

func TestBuilderMayHaveColumnReadsSelectAliases(t *testing.T) {
	const call = "/*call*/->pluck('total', 'group_id');"
	for _, c := range []struct {
		name, chain string
		want        bool
	}{
		{"raw alias", `Post::query()->selectRaw('posts.group_id, count(*) as total')`, true},
		{"raw alias in upper case, on a static call", `Post::selectRaw("group_id, COUNT(*) AS Total")`, true},
		{"raw alias in quotes", "Post::query()->selectRaw('count(*) as `total`')", true},
		{"raw alias after a comma in a call", `Post::query()->selectRaw('coalesce(max(a, 1), ",") as other, 1 as total')`, true},
		{"raw alias with bindings", `Post::query()->selectRaw('price * ? as total', [$tax])`, true},
		{"raw column of another table", `Post::query()->selectRaw('stats.total')`, true},
		{"another raw alias", `Post::query()->selectRaw('posts.group_id, count(*) as amount')`, false},
		{"another raw alias with bindings", `Post::query()->selectRaw('price * ? as amount', [$tax])`, false},
		{"every column, raw", `Post::query()->selectRaw('posts.*, max(created_at) as latest')`, false},
		{"raw alias without as", `Post::query()->selectRaw('count(*) total')`, true},
		{"raw expression without an alias", `Post::query()->selectRaw('count(*)')`, true},
		{"raw SQL cut short", `Post::query()->selectRaw('count(* as amount')`, true},
		{"raw SQL with a quote left open", `Post::query()->selectRaw('"a as amount')`, true},
		{"raw SQL closed twice", `Post::query()->selectRaw('a) as amount')`, true},
		{"empty raw SQL", `Post::query()->selectRaw('')`, true},
		{"raw SQL in a variable", `Post::query()->selectRaw($sql)`, true},
		{"raw SQL with a variable in it", `Post::query()->selectRaw("count(*) as $name")`, true},
		{"raw SQL put together", `Post::query()->selectRaw('count(*) as ' . $name)`, true},
		{"raw SQL missing", `Post::query()->selectRaw()`, true},
		{"subquery alias", `Post::query()->selectSub($sub, 'total')`, true},
		{"another subquery alias", `Post::query()->selectSub($sub->where('a', 1), 'amount')`, false},
		{"subquery alias in a variable", `Post::query()->selectSub($sub, $name)`, true},
		{"column alias", `Post::query()->select('group_id', 'votes as total')`, true},
		{"column alias in a list", `Post::query()->addSelect(['group_id', 'votes AS total'])`, true},
		{"column of another table", `Post::query()->select('stats.total')`, true},
		{"JSON path", `Post::query()->select('options->total')`, true},
		{"other columns", `Post::query()->select(['group_id', 'votes as amount', 'posts.*'])`, false},
		{"the column itself, which is checked where it is selected", `Post::query()->select('total')`, false},
		{"no column", `Post::query()->select()`, false},
		{"DB::raw alias", `Post::query()->select('group_id', DB::raw('count(*) as total'))`, true},
		{"qualified DB::raw alias", `Post::query()->select([\Illuminate\Support\Facades\DB::raw('count(*) as total')])`, true},
		{"another DB::raw alias", `Post::query()->select('group_id', DB::raw('count(*) as amount'))`, false},
		{"Expression alias", `Post::query()->select(new Expression('count(*) as total'))`, true},
		{"another Expression alias", `Post::query()->select(new \Illuminate\Database\Query\Expression('1 as amount'), 'group_id')`, false},
		{"keyed subquery", `Post::query()->addSelect(['total' => Vote::selectRaw('count(*) as c')->limit(1)])`, true},
		{"another keyed subquery", `Post::query()->addSelect(['amount' => Vote::select('id')->limit(1), 'group_id'])`, false},
		{"alias after another keyed subquery", `Post::query()->addSelect(['amount' => Vote::select('id')->limit(1), 'a as total'])`, true},
		{"columns in a variable", `Post::query()->select($columns)`, true},
		{"columns in a constant", `Post::query()->select(self::COLUMNS)`, true},
		{"columns from a call", `Post::query()->select(columns())`, true},
		{"alias in a closure", `Post::query()->when($flag, fn ($q) => $q->selectRaw('count(*) as total'))`, true},
		{"select as a property", `Post::query()->selectRaw`, true},
	} {
		if got := mayHaveTotal(t, c.chain+call); got != c.want {
			t.Errorf("%s: BuilderMayHaveColumn(total) = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestBuilderMayHaveColumnFollowsTheVariable(t *testing.T) {
	for body, want := range map[string]bool{
		"$q = Post::query();\n$q->selectRaw('count(*) as total');\n$q/*call*/->pluck('total');":                       true,
		"$q = Post::query()->selectRaw('count(*) as total');\n$q/*call*/->pluck('total');":                            true,
		"$q = Post::query()->selectRaw('count(*) as total');\n$q = Post::query();\n$q/*call*/->pluck('total');":       false,
		"$p = Post::query()->selectRaw('count(*) as total');\n$q = Post::query();\n$q/*call*/->pluck('total', 'id');": false,
	} {
		if got := mayHaveTotal(t, body); got != want {
			t.Errorf("%q: BuilderMayHaveColumn(total) = %v, want %v", body, got, want)
		}
	}
}

func builderMayHaveColumnAtMarker(t *testing.T, body, column string, withScope bool) bool {
	t.Helper()
	source := "<?php\nfunction run($flag, $items) {\n" + body + "\n}\n"
	at := strings.Index(source, joinCallMarker)
	if at < 0 {
		t.Fatalf("no %s in %q", joinCallMarker, body)
	}
	source = source[:at] + source[at+len(joinCallMarker):]
	line := strings.Count(source[:at], "\n")
	col := at - strings.LastIndex(source[:at], "\n") - 1
	var doc *scope.Document
	if withScope {
		doc = scope.Collect(source)
	}
	return BuilderMayHaveColumn(builderTokens(source), doc, line, col, column)
}

func TestBuilderMayHaveColumnOnASelectLeftOpen(t *testing.T) {
	if mayHaveTotal(t, "$q = Post::query();\n$q->select('votes as total';\n$q/*call*/->pluck('total');") {
		t.Error("the arguments of a call left open aren't read")
	}
}
