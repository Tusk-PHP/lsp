package scope

import (
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// body wraps statements in a function: the first of them is on line 3.
func body(lines ...string) string {
	return "<?php\nfunction f($c, $d, $list) {\n" + strings.Join(lines, "\n") + "\n}"
}

// A write in a branch that leaves doesn't reach the code after the branch.
func TestWritesInBranchesThatLeave(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want []int
	}{
		{"return", body(`$x = new A;`, `if ($c) { $x = new B; return; }`, `/*?*/$x;`), []int{3}},
		{"return a value", body(`$x = new A;`, `if ($c) { $x = new B; return $x; }`, `/*?*/$x;`), []int{3}},
		{"throw", body(`$x = new A;`, `if ($c) { $x = new B; throw new E($x); }`, `/*?*/$x;`), []int{3}},
		{"exit and die", body(`$x = new A;`, `if ($c) { $x = new B; exit; }`, `if ($d) { $x = new C; die(1); }`, `/*?*/$x;`), []int{3}},
		{"from a nested block", body(`$x = new A;`, `if ($c) { if ($d) { $x = new B; } return; }`, `/*?*/$x;`), []int{3}},
		{"the declaration", body(`if ($c) { $x = new A; return; }`, `if ($d) { $x = new B; }`, `/*?*/$x;`), []int{4}},
		{"a return in a nested branch says nothing about the rest", body(`$x = new A;`, `if ($c) { $x = new B; if ($d) { return; } }`, `/*?*/$x;`), []int{3, 4}},
		{"a braceless return may not run", body(`$x = new A;`, `if ($c) { $x = new B; if ($d) return; }`, `/*?*/$x;`), []int{3, 4}},
		{"nor one after else", body(`$x = new A;`, `if ($c) { $x = new B; if ($d) g(); else return; }`, `/*?*/$x;`), []int{3, 4}},
		{"nor one in the alternative syntax", body(`$x = new A;`, `if ($c) { $x = new B; if ($d): g(); return; endif; }`, `/*?*/$x;`), []int{3, 4}},
		{"a return after the alternative syntax does", body(`$x = new A;`, `if ($c) { $x = new B; foreach ($list as $i): g(); endforeach; return; }`, `/*?*/$x;`), []int{3}},
		{"a return in a closure leaves the closure only", body(`$x = new A;`, `if ($c) { $x = new B; $g = function () { return 1; }; }`, `/*?*/$x;`), []int{3, 4}},
		{"a break before the return", body(`$x = new A;`, `foreach ($list as $i) { $x = new B; if ($c) { break; } return; }`, `/*?*/$x;`), []int{3, 4}},
		{"goto before the return", body(`$x = new A;`, `if ($c) { $x = new B; if ($d) { goto end; } return; }`, `end:`, `/*?*/$x;`), []int{3, 4}},
		{"thrown inside a try, read in its catch", body(`$x = new A;`, `try { if ($c) { $x = new B; throw new E; } } catch (E $e) { /*?*/$x; }`), []int{3, 4}},
		{"returned inside a try, read in its finally", body(`$x = new A;`, `try { if ($c) { $x = new B; return; } } finally { /*?*/$x; }`), []int{3, 4}},
		{"returned in a catch, read in the finally", body(`$x = new A;`, `try { g(); } catch (E $e) { $x = new B; return; } finally { /*?*/$x; }`), []int{3, 4}},
		{"returned in a catch, read after it", body(`$x = new A;`, `try { g(); } catch (E $e) { $x = new B; return; }`, `/*?*/$x;`), []int{3}},
		{"later in the loop, a branch that returns", body(`$x = new A;`, `foreach ($list as $i) {`, `/*?*/$x;`, `if ($c) { $x = new B; return; }`, `}`), []int{3}},
		{"the declaration later in the loop", body(`foreach ($list as $i) {`, `if ($d) { $x = new C; }`, `/*?*/$x;`, `if ($c) { $x = new B; return; }`, `}`), []int{4}},

		{"continue, past the loop's own write", body(`foreach ($list as $i) {`, `$x = new A;`, `if ($c) { $x = new B; continue; }`, `/*?*/$x;`, `}`), []int{4}},
		{"break, past the loop's own write", body(`foreach ($list as $i) {`, `$x = new A;`, `if ($c) { $x = new B; break; }`, `/*?*/$x;`, `}`), []int{4}},
		{"break with nothing to come around again", body(`$x = new A;`, `foreach ($list as $i) {`, `if ($c) { $x = new B; break; }`, `/*?*/$x;`, `}`), []int{3}},
		{"continue comes around again", body(`$x = new A;`, `foreach ($list as $i) {`, `if ($c) { $x = new B; continue; }`, `/*?*/$x;`, `}`), []int{3, 5}},
		{"break comes around in an outer loop", body(`$x = new A;`, `while ($d) { foreach ($list as $i) {`, `if ($c) { $x = new B; break; }`, `/*?*/$x;`, `} }`), []int{3, 5}},
		{"a foreach variable is written again each turn", body(`foreach ($list as $x) {`, `if ($c) { $x = new B; continue; }`, `/*?*/$x;`, `}`), []int{3}},
		{"break, read after the loop", body(`$x = new A;`, `foreach ($list as $i) {`, `if ($c) { $x = new B; break; }`, `}`, `/*?*/$x;`), []int{3, 5}},
		{"break 2 isn't followed", body(`while ($d) { foreach ($list as $i) {`, `$x = new A;`, `if ($c) { $x = new B; break 2; }`, `/*?*/$x;`, `} }`), []int{4, 5}},
		{"continue in a switch leaves the switch", body(`$x = new A;`, `switch ($c) { case 1:`, `if ($d) { $x = new B; continue; }`, `/*?*/$x;`, `}`), []int{3}},

		{"break leaves a loop without braces inside", body(`while ($d) { $x = new A;`, `foreach ($list as $i) if ($c) { $x = new B; break; }`, `/*?*/$x;`, `}`), []int{3, 4}},
		{"and from its else", body(`while ($d) { $x = new A;`, `foreach ($list as $i) if ($c) { g(); } else { $x = new B; break; }`, `/*?*/$x;`, `}`), []int{3, 4}},
		{"and from a do without braces", body(`while ($d) { $x = new A;`, `do if ($c) { $x = new B; break; } while ($d);`, `/*?*/$x;`, `}`), []int{3, 4}},
		{"a break in a catch isn't followed", body(`while ($d) { $x = new A;`, `foreach ($list as $i) try { g(); } catch (E $e) { $x = new B; break; }`, `/*?*/$x;`, `}`), []int{3, 4}},
		{"a write in the arm before, replaced there", body(`$x = new A;`, `switch ($c) {`, `case 1: $x = new B; $x = new C;`, `case 2: /*?*/$x;`, `}`), []int{3, 5}},

		{"an else that leaves completes the chain", body(`$x = new A;`, `if ($c) { $x = new B; } else { return; }`, `/*?*/$x;`), []int{4}},
		{"an if that leaves does too", body(`$x = new A;`, `if ($c) { return; } elseif ($d) { $x = new B; } else { $x = new C; }`, `/*?*/$x;`), []int{4, 4}},
		{"a branch that breaks out doesn't", body(`$x = new A;`, `foreach ($list as $i) { if ($c) { $x = new B; } else { break; } }`, `/*?*/$x;`), []int{3, 4}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, _ := reachingLines(t, tt.src, "$x")
			if !slices.Equal(got, tt.want) {
				t.Errorf("writes reaching the read are on lines %v, want %v", got, tt.want)
			}
		})
	}
}

// A switch with a default whose every arm assigns replaces the value from
// before it.
func TestSwitchThatAssignsInEveryArm(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want []int
	}{
		{"every arm", body(`$x = new A;`, `switch ($c) {`, `case 1: $x = new B; break;`, `default: $x = new C;`, `}`, `/*?*/$x;`), []int{5, 6}},
		{"after other statements", body(`$x = new A;`, `switch ($c) {`, `case 1: g(); $x = new B; break;`, `default: g(); $x = new C; break;`, `}`, `/*?*/$x;`), []int{5, 6}},
		{"labels sharing an arm", body(`$x = new A;`, `switch ($c) {`, `case 1:`, `case 2: $x = new B; break;`, `default: $x = new C;`, `}`, `/*?*/$x;`), []int{6, 7}},
		{"an arm that falls into one that assigns", body(`$x = new A;`, `switch ($c) {`, `case 1: g();`, `case 2: $x = new B; break;`, `default: $x = new C;`, `}`, `/*?*/$x;`), []int{6, 7}},
		{"an arm that leaves", body(`$x = new A;`, `switch ($c) {`, `case 1: $x = new B; break;`, `case 2: return;`, `default: throw new E;`, `}`, `/*?*/$x;`), []int{5}},
		{"the default first", body(`$x = new A;`, `switch ($c) {`, `default: $x = new C; break;`, `case 1: $x = new B;`, `}`, `/*?*/$x;`), []int{5, 6}},
		{"no default", body(`$x = new A;`, `switch ($c) {`, `case 1: $x = new B; break;`, `case 2: $x = new C;`, `}`, `/*?*/$x;`), []int{3, 5, 6}},
		{"an arm without a write", body(`$x = new A;`, `switch ($c) {`, `case 1: g(); break;`, `default: $x = new C;`, `}`, `/*?*/$x;`), []int{3, 6}},
		{"a last arm without a write", body(`$x = new A;`, `switch ($c) {`, `case 1: $x = new B; break;`, `default: g();`, `}`, `/*?*/$x;`), []int{3, 5}},
		{"a break before the write", body(`$x = new A;`, `switch ($c) {`, `case 1: if ($d) { break; } $x = new B; break;`, `default: $x = new C;`, `}`, `/*?*/$x;`), []int{3, 5, 6}},
		{"a write under a condition", body(`$x = new A;`, `switch ($c) {`, `case 1: if ($d) { $x = new B; } break;`, `default: $x = new C;`, `}`, `/*?*/$x;`), []int{3, 5, 6}},
		{"a write under the alternative syntax", body(`$x = new A;`, `switch ($c) {`, `case 1: if ($d): g(); $x = new B; endif; break;`, `default: $x = new C;`, `}`, `/*?*/$x;`), []int{3, 5, 6}},
		{"a return under the alternative syntax", body(`$x = new A;`, `switch ($c) {`, `case 1: if ($d): return; endif; break;`, `default: $x = new C;`, `}`, `/*?*/$x;`), []int{3, 6}},
		{"the default of an alternative switch inside", body(`$x = new A;`, `switch ($c) {`, `case 1: switch ($d): default: $x = new B; endswitch;`, `}`, `/*?*/$x;`), []int{3, 5}},
		{"a continue that leaves for the loop around", body(`$x = new A;`, `foreach ($list as $i) { switch ($c) {`, `case 1: continue 2;`, `default: $x = new C;`, `} }`, `/*?*/$x;`), []int{3, 6}},
		{"in a try, read in its catch", body(`$x = new A;`, `try { switch ($c) {`, `case 1: $x = new B; break;`, `default: $x = new C;`, `} } catch (E $e) { /*?*/$x; }`), []int{3, 5, 6}},
		{"a write right after a label holds in its arm", body(`$x = new A;`, `switch ($c) {`, `case 1: $x = new B;`, `/*?*/$x;`, `}`), []int{5}},
		{"but not in the next", body(`$x = new A;`, `switch ($c) {`, `case 1: $x = new B;`, `case 2: /*?*/$x;`, `}`), []int{3, 5}},
		{"a write between the brace and the first label never runs", body(`$x = new A;`, `switch ($c) { $x = new B;`, `default: /*?*/$x;`, `}`), []int{3, 4}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, _ := reachingLines(t, tt.src, "$x")
			if !slices.Equal(got, tt.want) {
				t.Errorf("writes reaching the read are on lines %v, want %v", got, tt.want)
			}
		})
	}
}

// `$x += 1` gives a new value: a write to ReachingWrites, but still a use of
// the variable to everything that lists its uses.
func TestCompoundAssignmentsAreWrites(t *testing.T) {
	src := body(`$x = 1;`, `$x += 1.5;`, `/*?*/$x;`)
	got, reach := reachingLines(t, src, "$x")
	if !slices.Equal(got, []int{4}) || !reach.Single() {
		t.Errorf("writes reaching the read are on lines %v (%+v), want the += on 4", got, reach)
	}

	doc := Collect(src)
	var b *Binding
	for _, cand := range doc.Bindings {
		if cand.Name == "$x" {
			b = cand
		}
	}
	if len(b.Writes) != 0 || len(b.References) != 2 {
		t.Errorf("Writes %v, References %v: the += should stay a reference", b.Writes, b.References)
	}
	if !b.Rebinds[0].Compound || !b.ReadsItself(0) {
		t.Errorf("the += should be compound and read itself: %+v", b.Rebinds[0])
	}
	if site := b.Site(0); site.RHS != (textpos.Position{Line: 3, Character: 6}) || !site.Statement {
		t.Errorf("Site = %+v", site)
	}

	read := textpos.Position{Line: 4, Character: 6}
	if reach := doc.ReachingAssignments(b, read); !slices.Equal(reach.Writes, []int{DeclWrite}) {
		t.Errorf("ReachingAssignments = %+v, want the declaration", reach)
	}
	if reach := doc.ReachingAssignments(b, textpos.Position{Line: 3, Character: 1}); reach.OnWrite || !slices.Equal(reach.Writes, []int{DeclWrite}) {
		t.Errorf("ReachingAssignments on the += = %+v, want a read of the declaration", reach)
	}
}

func TestCompoundAssignmentsThatAreNotTheVariables(t *testing.T) {
	for _, line := range []string{`$this->$x += 1;`, `$x[0] += 1;`, `$x->n += 1;`} {
		got, _ := reachingLines(t, body(`$x = 1;`, line, `/*?*/$x;`), "$x")
		if !slices.Equal(got, []int{3}) {
			t.Errorf("%s: writes reaching the read are on lines %v, want 3", line, got)
		}
	}
}

// Source that isn't PHP yet is read without a panic, and nothing in it is taken
// to leave.
func TestLeavingInBrokenSource(t *testing.T) {
	for _, src := range []string{
		"<?php ): return; $x = 1; $x += 2;",
		"<?php name: $x = 1; $x = 2;",
		"<?php } return; { $x = 1; $x = 2; break; }",
		"<?php if ($c): { $x = 1; $x = 2; return; ",
		"<?php endif; { $x = 1; $x = 2;",
	} {
		doc := Collect(src)
		b := doc.Bindings[0]
		reach := doc.ReachingWrites(b, textpos.Position{Character: len(src)})
		if !slices.Equal(reach.Writes, []int{0}) {
			t.Errorf("%s: %+v, want the second write", src, reach)
		}
	}
}

func TestStaticVariablesAreMarked(t *testing.T) {
	doc := Collect(body(`static $a, $b = 1;`, `global $g;`, `$x = 1;`))
	got := map[string]bool{}
	for _, b := range doc.Bindings {
		got[b.Name] = b.Static
	}
	if !got["$a"] || !got["$b"] || got["$g"] || got["$x"] {
		t.Errorf("Static = %v, want $a and $b", got)
	}
}
