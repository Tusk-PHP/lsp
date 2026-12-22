package analyzer

import (
	"context"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
)

// A constant named like the variable: the name in `${qty}` is the variable's,
// never the constant's.
const renameBracedSource = `<?php
const qty = 1;
function total(int $qty) {
    echo "${qty} items";
    return $qty * qty;
}
`

func TestRenameFromBracedVariable(t *testing.T) {
	uri := "file:///braced.php"
	a, read := setupRenameAnalyzer(map[string]string{uri: renameBracedSource})
	onName := protocol.Position{Line: 3, Character: strings.Index("    echo \"${qty} items\";", "${qty}") + 3}

	prep := a.PrepareRename(uri, renameBracedSource, onName)
	if prep == nil {
		t.Fatal("no prepareRename on ${qty}")
	}
	want := protocol.Range{Start: protocol.Position{Line: 3, Character: 12}, End: protocol.Position{Line: 3, Character: 15}}
	if prep.Range != want || prep.Placeholder != "qty" {
		t.Errorf("prepareRename = %+v, want range %v and placeholder qty", prep, want)
	}

	for _, newName := range []string{"count", "$count"} {
		edit, _ := a.Rename(context.Background(), uri, renameBracedSource, onName, newName, read)
		if edit == nil {
			t.Fatalf("no rename to %s", newName)
		}
		if len(edit.Changes) != 1 {
			t.Errorf("rename to %s touches %d files", newName, len(edit.Changes))
		}
		got := applyEdits(renameBracedSource, edit.Changes[uri])
		wantText := strings.NewReplacer("int $qty", "int $count", "${qty}", "${count}", "return $qty", "return $count").Replace(renameBracedSource)
		if got != wantText {
			t.Errorf("rename to %s:\n%s\nwant:\n%s", newName, got, wantText)
		}
	}
}
