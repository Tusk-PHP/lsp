//go:build !windows

package lsp

import "testing"

func TestAFileURIOnAnotherHostIsIndexedUnderTheClientsURIUntilClosed(t *testing.T) {
	t.Parallel()
	assertIndexedUnderTheClientsURIUntilClosed(t, "file://server/share/Scratch.php")
}
