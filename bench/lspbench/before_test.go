package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/document"
)

// Replaying a burst's edits, as a server would, types the text one character
// at a time and leaves the document as it started, in either sync mode.
func TestBurstEditsTypeAndDeleteTheText(t *testing.T) {
	src := "<?php\n// ünïcode before\n$order->\n"
	at := strings.Index(src, "->") + 2
	for _, incremental := range []bool{true, false} {
		edits := burstEdits(src, at, "getTötal()", 3, incremental)
		if want := 3 * 2 * len([]rune("getTötal()")); len(edits) != want {
			t.Fatalf("incremental=%v: %d edits, want %d", incremental, len(edits), want)
		}
		text := src
		for i, edit := range edits {
			var change document.Change
			raw, _ := json.Marshal(edit)
			var wire struct {
				Range *struct {
					Start, End struct{ Line, Character int }
				}
				Text string
			}
			if err := json.Unmarshal(raw, &wire); err != nil {
				t.Fatal(err)
			}
			change.Text = wire.Text
			if wire.Range != nil {
				change.Range = &document.Range{
					Start: document.Position{Line: wire.Range.Start.Line, Character: wire.Range.Start.Character},
					End:   document.Position{Line: wire.Range.End.Line, Character: wire.Range.End.Character},
				}
			}
			var err error
			if text, err = document.Apply(text, document.UTF16, []document.Change{change}); err != nil {
				t.Fatalf("incremental=%v: edit %d: %v", incremental, i, err)
			}
			if i == len([]rune("getTötal()"))-1 && text != src[:at]+"getTötal()"+src[at:] {
				t.Fatalf("incremental=%v: after typing, text = %q", incremental, text)
			}
		}
		if text != src {
			t.Fatalf("incremental=%v: the burst left %q", incremental, text)
		}
	}
}

func TestRenamedFilesReadsBothEditShapes(t *testing.T) {
	changes := `{"changes":{"file:///a.php":[{},{}],"file:///b.php":[{}],"file:///c.php":[]}}`
	if files, n := renamedFiles(json.RawMessage(changes)); len(files) != 2 || n != 3 {
		t.Errorf("changes: %v, %d edits", files, n)
	}
	docChanges := `{"documentChanges":[{"textDocument":{"uri":"file:///a.php"},"edits":[{}]},{"textDocument":{"uri":"file:///a.php"},"edits":[{}]}]}`
	if files, n := renamedFiles(json.RawMessage(docChanges)); len(files) != 1 || n != 2 {
		t.Errorf("documentChanges: %v, %d edits", files, n)
	}
}

func TestBeforeNeedsExactlyOneChange(t *testing.T) {
	for name, c := range map[string]Case{
		"none":        {Feature: "completion", File: "a.php", Before: &Before{}},
		"both":        {Feature: "completion", File: "a.php", Before: &Before{Typing: &Typing{Text: "x"}, WriteFile: &DiskWrite{Path: "b.php"}}},
		"diagnostics": {Feature: "diagnostics", File: "a.php", Before: &Before{Typing: &Typing{Text: "x"}}},
		"outside":     {Feature: "workspaceSymbol", Before: &Before{WriteFile: &DiskWrite{Path: "../b.php"}}},
	} {
		if c.validateBefore() == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	ok := Case{Feature: "completion", File: "a.php", Before: &Before{Typing: &Typing{Text: "x"}}}
	if err := ok.validateBefore(); err != nil {
		t.Error(err)
	}
}
