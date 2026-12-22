package analyzer

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
)

func TestRenameVariableStaysInItsScope(t *testing.T) {
	for _, tt := range []struct {
		name, source, want string
	}{
		{
			"a function's variable of the same name",
			`<?php $x = 1; function f() { return $x; } echo $x;`,
			`<?php $new = 1; function f() { return $x; } echo $new;`,
		},
		{
			"a nested arrow function's parameter",
			`<?php function g(){ $x = 1; return [fn($a) => fn($x) => $x, $x]; }`,
			`<?php function g(){ $new = 1; return [fn($a) => fn($x) => $x, $new]; }`,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			uri := "file:///scopes.php"
			a, read := setupRenameAnalyzer(map[string]string{uri: tt.source})
			pos := protocol.Position{Character: strings.Index(tt.source, "$x") + 1}
			edit, err := a.Rename(t.Context(), uri, tt.source, pos, "new", read)
			if err != nil || edit == nil {
				t.Fatalf("no rename: %v", err)
			}
			if got := applyEdits(tt.source, edit.Changes[uri]); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

// A set hook's implicit $value is a name PHP gives it: there's no declaration
// to rename with its uses.
func TestImplicitHookValueIsNotRenamed(t *testing.T) {
	source := `<?php class A { public int $value; public int $p { set => $value * 2 + $value . "${value}"; } }`
	uri := "file:///hook.php"
	a, read := setupRenameAnalyzer(map[string]string{uri: source})
	for _, at := range []string{"$value * 2", "set =>", "{value}"} {
		pos := protocol.Position{Character: strings.Index(source, at) + 1}
		if prep := a.PrepareRename(uri, source, pos); prep != nil {
			t.Errorf("prepareRename on %s = %+v, want none", at, prep)
		}
		if edit, err := a.Rename(t.Context(), uri, source, pos, "$new", read); edit != nil || err != nil {
			t.Errorf("rename on %s = %+v, %v, want neither", at, edit, err)
		}
	}

	onValue := protocol.Position{Character: strings.Index(source, "$value * 2") + 1}
	if linked := a.LinkedEditingRanges(uri, source, onValue); linked != nil {
		t.Errorf("linked editing ranges = %+v, want none", linked)
	}
	var got []string
	for _, h := range highlightVariableOccurrences(source, onValue, "$value") {
		got = append(got, source[h.Range.Start.Character:h.Range.End.Character])
	}
	if strings.Join(got, " ") != "$value $value value" {
		t.Errorf("highlights = %q, want the three reads", got)
	}

	explicit := `<?php class A { public int $p { set(int $value) => $value * 2; } }`
	a, read = setupRenameAnalyzer(map[string]string{uri: explicit})
	pos := protocol.Position{Character: strings.Index(explicit, "$value") + 1}
	edit, err := a.Rename(t.Context(), uri, explicit, pos, "$new", read)
	if err != nil || edit == nil {
		t.Fatalf("no rename of a written parameter: %v", err)
	}
	if got, want := applyEdits(explicit, edit.Changes[uri]), strings.ReplaceAll(explicit, "$value", "$new"); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestRenameOntoAVariableOfAnotherScope(t *testing.T) {
	uri := "file:///scopes.php"
	for _, tt := range []struct {
		source, newName string
		allowed         bool
	}{
		{`<?php $old = 1; function f() { $x = 2; return $x; } echo $old;`, "x", true},
		{`<?php $x = 1; function f($old) { return $old + $x; }`, "x", false},
		{`<?php class A { public int $p { set { $old = 1; $this->p = $value + $old; } } }`, "value", false},
		{`<?php $old = 1; class A { public int $p { set => $value * 2; } } echo $old;`, "value", true},
	} {
		a, read := setupRenameAnalyzer(map[string]string{uri: tt.source})
		pos := protocol.Position{Character: strings.Index(tt.source, "$old") + 1}
		edit, err := a.Rename(t.Context(), uri, tt.source, pos, tt.newName, read)
		if (edit != nil) != tt.allowed || (err == nil) != tt.allowed {
			t.Errorf("to $%s in %s: got %v, %v, want allowed = %v", tt.newName, tt.source, edit, err, tt.allowed)
		}
	}
}
