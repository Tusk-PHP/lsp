package resolve

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/token"
)

// A framework is asked about a function's or method's parameter that declares
// no type, and about nothing else.
func TestCallbackParamIsAskedAboutUntypedParameters(t *testing.T) {
	src := `<?php
namespace App;
function first($a) { $a; }
function save($a, $b, int $c, $d = 1) {
    $b;
    $c;
    $d;
    $e = 1; $e;
    $unset;
    (function ($inner) use ($b) { $inner; $b . 'captured'; })();
    if ($a) { $a = 'text'; }
    $a . 'either';
    $a = 2;
    $a . 'reassigned';
}
class Listener {
    /** @param int $documented */
    public function on($x, $y, $documented) { $y; $documented; }
}
$listener = new class {
    public function handle($anonymous) {
        $anonymous;
    }
};
$b = $b . 'outside';
`
	idx := symbols.NewIndex()
	idx.IndexFile("file:///a.php", src)
	e := NewEngine(idx)
	resolveAt := func(marker string) string {
		i := strings.Index(src, marker)
		if i < 0 {
			t.Fatalf("no %q", marker)
		}
		name := marker[:strings.IndexAny(marker, "; ")]
		pos := textpos.Position{Line: strings.Count(src[:i], "\n"), Character: i - strings.LastIndex(src[:i], "\n") - 1}
		r := e.Resolver()
		return r.ResolveVariableTypeTyped(name, r.Lines(src), pos, parser.ParseFile(src, token.Latest)).FullString()
	}
	if got := resolveAt("$b;"); got != "" {
		t.Errorf("without a framework, $b = %q", got)
	}
	e = NewEngine(idx) // the first one keeps its answers
	e.CallbackParam = func(r *Resolver, site CallbackParamSite) ResolvedType {
		class := site.Class
		if strings.Contains(class, "@") || strings.Contains(class, "anonymous") {
			class = "anonymous"
		}
		return r.DocType(fmt.Sprintf("\\%s\\%s\\P%d", strings.ReplaceAll("_"+class, `\`, "_"), strings.ReplaceAll(site.Function, `\`, "_"), site.Index), nil)
	}
	for marker, want := range map[string]string{
		"$a; }":             `_\App_first\P0`,
		"$b;":               `_\App_save\P1`,
		"$c;":               "int",
		"$d;":               `_\App_save\P3`,
		"$e;":               "int",
		"$unset;":           "",
		"$inner; ":          "",
		"$b . 'captured'":   `_\App_save\P1`,
		"$a . 'either'":     `_\App_save\P0|string`,
		"$a . 'reassigned'": "int",
		"$y; ":              `_App_Listener\on\P1`,
		"$documented; }":    "int",
		"$anonymous;":       `_anonymous\handle\P0`,
		"$b . 'outside'":    "",
	} {
		if got := resolveAt(marker); got != want {
			t.Errorf("%s = %q, want %q", marker, got, want)
		}
	}
}

// A framework that types closures' parameters is told the call the closure is
// passed to, a function the project doesn't declare included.
func TestClosureParamIsToldTheCall(t *testing.T) {
	src := "<?php\nclass Hooks { public function on($name, $callback) {} }\nlisten('saved', 10, function ($a, $b) { $b; });\n(new Hooks)->on('x', function ($c) { $c; });\n$unknown->on('x', function ($d) { $d; });\n"
	idx := symbols.NewIndex()
	idx.IndexFile("file:///a.php", src)
	e := NewEngine(idx)
	var sites []string
	e.ClosureParam = func(_ *Resolver, site ClosureParamSite) ResolvedType {
		callee := ""
		if site.Callee != nil {
			callee = site.Callee.FQN
		}
		closure := site.Closure.Value.Bounds().Text(site.Source)
		sites = append(sites, fmt.Sprintf("%s#%d %q %q args=%d %.8s", site.Name, site.Index, site.Function, callee, len(site.Args), closure))
		return ResolvedType{FQN: "int"}
	}
	r := e.Resolver()
	file := parser.ParseFile(src, token.Latest)
	for i, want := range []string{"$b;:int", "$c;:int", "$d;:"} {
		name, typ, _ := strings.Cut(want, ":")
		off := strings.Index(src, name)
		pos := textpos.Position{Line: i + 2, Character: off - strings.LastIndex(src[:off], "\n") - 1}
		if got := r.ResolveVariableTypeTyped(name[:2], r.Lines(src), pos, file).FullString(); got != typ {
			t.Errorf("%s = %q, want %q", name, got, typ)
		}
	}
	want := []string{`b#1 "listen" "" args=3 function`, `c#0 "" "Hooks::on" args=2 function`}
	if strings.Join(sites, "\n") != strings.Join(want, "\n") {
		t.Errorf("asked about\n%s\nwant\n%s", strings.Join(sites, "\n"), strings.Join(want, "\n"))
	}
}
