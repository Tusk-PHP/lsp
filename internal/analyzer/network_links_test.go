package analyzer

import (
	"strings"
	"testing"
)

func TestDocumentLinksDontLookForAFileOnAnotherMachine(t *testing.T) {
	a := &Analyzer{}
	var asked []string
	exists := func(path string) bool { asked = append(asked, path); return true }
	source := "<?php\nrequire '//host/share/a.php';\nrequire '\\\\\\\\host\\share\\b.php';\ninclude '/??/UNC/host/share/c.php';\n"
	if links := a.DocumentLinks("file:///app/x.php", source, "/app", exists); len(links) != 0 || len(asked) != 0 {
		t.Errorf("links %v, looked for %s", links, strings.Join(asked, ", "))
	}
	if links := a.DocumentLinks("file:///app/x.php", "<?php\nrequire '/srv/a.php';\n", "/app", exists); len(links) != 1 {
		t.Errorf("a file of this machine is linked: %v", links)
	}
}
