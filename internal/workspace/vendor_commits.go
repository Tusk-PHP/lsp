package workspace

import (
	"time"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// vendorCommitBatch is how many vendor files are committed to the index
// under one lock.
const vendorCommitBatch = 256

// firstAnswerWindow is how long, from the start of a pass, vendor files are
// committed one by one. An editor asks its first questions as soon as the
// server is up, and each time they read the index they would wait for a whole
// batch.
const firstAnswerWindow = 200 * time.Millisecond

// vendorCommits puts the files of a pass over the Composer dependencies in the
// index, in the order they are added. After firstAnswerWindow it does so in
// batches: one lock per file keeps the workers, which read the index before
// parsing, waiting.
type vendorCommits struct {
	commit     func([]*symbols.PreparedFile)
	now        func() time.Time
	batchAfter time.Time
	batch      []*symbols.PreparedFile
}

func newVendorCommits(commit func([]*symbols.PreparedFile), now func() time.Time) *vendorCommits {
	return &vendorCommits{
		commit:     commit,
		now:        now,
		batchAfter: now().Add(firstAnswerWindow),
		batch:      make([]*symbols.PreparedFile, 0, vendorCommitBatch),
	}
}

func (c *vendorCommits) add(p *symbols.PreparedFile) {
	c.batch = append(c.batch, p)
	if len(c.batch) == vendorCommitBatch || c.now().Before(c.batchAfter) {
		c.flush()
	}
}

// flush commits the files added that aren't in the index yet.
func (c *vendorCommits) flush() {
	if len(c.batch) == 0 {
		return
	}
	c.commit(c.batch)
	c.batch = c.batch[:0]
}
