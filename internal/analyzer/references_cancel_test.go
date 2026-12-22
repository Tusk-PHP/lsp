package analyzer

import (
	"context"
	"fmt"
	"runtime"
	"sync/atomic"
	"testing"
)

// cancelWorkspace is a class used in many files, so that a scan for its
// references reads every one of them.
func cancelWorkspace(files int) map[string]string {
	sources := map[string]string{"file:///User.php": "<?php\nnamespace App;\nclass User {}\n"}
	for i := range files {
		sources[fmt.Sprintf("file:///use%d.php", i)] = fmt.Sprintf("<?php\nnamespace App;\nfunction use%d(User $u) {}\n", i)
	}
	return sources
}

func TestCancelledContextStopsTheReferencesScan(t *testing.T) {
	const files = 400
	sources := cancelWorkspace(files)
	a, read := setupRenameAnalyzer(sources)
	sym := a.index.Lookup(`App\User`)
	if sym == nil {
		t.Fatal(`App\User is not indexed`)
	}
	uris := make([]string, 0, len(sources))
	for uri := range sources {
		uris = append(uris, uri)
	}
	target := a.referenceTargetOf(sym)

	var reads atomic.Int64
	counting := func(uri string) string {
		reads.Add(1)
		return read(uri)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	a.occurrencesInFiles(ctx, a.engine.Resolver(), uris, target, counting)
	if n := reads.Load(); n != 0 {
		t.Errorf("a scan whose context is already done reads no file, read %d", n)
	}

	const cancelAfter = 20
	reads.Store(0)
	ctx, cancel = context.WithCancel(t.Context())
	defer cancel()
	cancelling := func(uri string) string {
		if reads.Add(1) == cancelAfter {
			cancel()
		}
		return read(uri)
	}
	a.occurrencesInFiles(ctx, a.engine.Resolver(), uris, target, cancelling)
	// Each worker may finish the file it holds when the context is cancelled.
	if n, most := reads.Load(), int64(cancelAfter+runtime.GOMAXPROCS(0)); n > most {
		t.Errorf("a scan cancelled after %d files stops taking files: read %d of %d, at most %d expected", cancelAfter, n, len(uris), most)
	}

	if refs := a.References(ctx, "file:///User.php", sources["file:///User.php"], positionOf(t, sources["file:///User.php"], "User {}"), read); len(refs.Locations) != 0 || len(refs.Sources) != 0 {
		t.Errorf("cancelled references return nothing, not a partial result: %d locations", len(refs.Locations))
	}
	if edit, _ := a.Rename(ctx, "file:///User.php", sources["file:///User.php"], positionOf(t, sources["file:///User.php"], "User {}"), "Member", read); edit != nil {
		t.Errorf("a cancelled rename returns no edit, not a partial one: %d files", len(edit.Changes))
	}
	if refs := a.References(t.Context(), "file:///User.php", sources["file:///User.php"], positionOf(t, sources["file:///User.php"], "User {}"), read); len(refs.Locations) != files+1 {
		t.Errorf("uncancelled references find the declaration and every use: got %d, want %d", len(refs.Locations), files+1)
	}
}
