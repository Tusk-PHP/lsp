package analyzer

import (
	"context"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
)

func TestRenameIsRefusedOnTheAsOfAnImport(t *testing.T) {
	const useURI = "file:///use.php"
	other := "<?php\nnamespace Other;\nclass Box {}\nfunction fn1() {}\nconst CC = 1;\n"
	for _, statement := range []string{
		`use Other\Box as Mine;`,
		`use Other\{Box as Mine};`,
		`use function Other\fn1 as mine;`,
		`use const Other\CC as MINE;`,
	} {
		src := "<?php\nnamespace App;\n" + statement + "\n"
		a, read := setupRenameAnalyzer(map[string]string{"file:///other.php": other, useURI: src})
		pos := protocol.Position{Line: 2, Character: strings.Index(statement, " as ") + 2}
		if got := a.PrepareRename(useURI, src, pos); got != nil {
			t.Errorf("%s: rename is offered on `as`: %+v", statement, got)
		}
		if got, _ := a.Rename(context.Background(), useURI, src, pos, "Renamed", read); got != nil {
			t.Errorf("%s: renaming `as` edits %+v", statement, got.Changes)
		}
	}
}
