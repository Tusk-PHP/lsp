package inlayhint

import (
	"slices"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestHintsInAStubNameItsOwnParameters(t *testing.T) {
	const stub = "file:///app/tests/Access.php"
	src := "<?php\nclass Access {\n    function take($fake) {}\n    function run() {\n        $this->take(1);\n    }\n}\n"
	idx := symbols.NewIndex()
	idx.IndexFile("file:///app/src/Access.php", "<?php\nclass Access { function take($real) {} }\n")
	idx.IndexFile(stub, src)
	cfg := *allCfg()
	cfg.SuppressSingleParam = false
	if got := paramLabels(NewProvider(idx, nil).GetInlayHints(stub, src, &cfg), 4); !slices.Equal(got, []string{"fake:"}) {
		t.Errorf("hints are %v", got)
	}
}
