package workspace

import (
	"slices"
	"testing"
	"time"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// While the editor's first requests are likely to be waiting for the index,
// each vendor file is committed on its own; afterwards they are committed
// vendorCommitBatch at a time, and what is left of the last batch by flush.
func TestVendorCommitsStartOneByOne(t *testing.T) {
	now := time.Unix(0, 0)
	var sizes []int
	c := newVendorCommits(func(files []*symbols.PreparedFile) { sizes = append(sizes, len(files)) }, func() time.Time { return now })

	for range 3 {
		c.add(nil)
	}
	if !slices.Equal(sizes, []int{1, 1, 1}) {
		t.Fatalf("at the start committed %v at a time, want each file on its own", sizes)
	}

	sizes, now = nil, now.Add(firstAnswerWindow)
	for range vendorCommitBatch + 2 {
		c.add(nil)
	}
	if !slices.Equal(sizes, []int{vendorCommitBatch}) {
		t.Fatalf("later committed %v at a time, want one batch of %d", sizes, vendorCommitBatch)
	}

	c.flush()
	if !slices.Equal(sizes, []int{vendorCommitBatch, 2}) {
		t.Errorf("after flush committed %v, want the last 2 files too", sizes)
	}
	c.flush()
	if len(sizes) != 2 {
		t.Errorf("a second flush committed %v again", sizes[2:])
	}
}
