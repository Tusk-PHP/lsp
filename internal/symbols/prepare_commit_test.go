package symbols

import "testing"

// Files prepared on several goroutines and committed in walk order must end
// up as indexing them one at a time leaves them, even when the walk meets
// the same file twice and both copies are prepared before either commits.
func TestCommitFileMatchesIndexingInOrder(t *testing.T) {
	const a, b = "file:///vendor/a/bootstrap.php", "file:///vendor/a/bootstrap80.php"
	src := `<?php function polyfilled() {} class Shared {}`

	for _, from := range []SymbolSource{SourceVendor, SourceProject} {
		serial := NewIndex()
		serial.IndexFileWithSource(a, src, from)
		serial.IndexFileWithSource(b, src, from)
		serial.IndexFileWithSource(a, src, from)

		prepared := NewIndex()
		first := prepared.PrepareFile(a, src, from)
		second := prepared.PrepareFile(b, src, from)
		again := prepared.PrepareFile(a, src, from)
		prepared.CommitFile(first)
		prepared.CommitFile(second)
		prepared.CommitFile(again)

		for _, fqn := range []string{"polyfilled", "Shared"} {
			want, got := serial.Lookup(fqn), prepared.Lookup(fqn)
			if want == nil || got == nil {
				t.Fatalf("source %v: %s not indexed", from, fqn)
			}
			if want.URI != got.URI {
				t.Errorf("source %v: %s resolves to %s, want %s", from, fqn, got.URI, want.URI)
			}
		}
	}
}

func TestPrepareFileSkipsTextIndexedAlready(t *testing.T) {
	idx := NewIndex()
	const uri, src = "file:///app/a.php", `<?php class A {}`
	idx.IndexFileWithSource(uri, src, SourceProject)
	if p := idx.PrepareFile(uri, src, SourceProject); p != nil {
		t.Errorf("PrepareFile() = %v, want nil for text indexed already", p)
	}
	idx.CommitFile(nil)
	if idx.Lookup("A") == nil {
		t.Error("A was dropped")
	}
}

// A batch committed under one lock ends up as committing its files one at a
// time does: in order, a file met twice kept once, and nil entries skipped.
func TestCommitFilesMatchesCommittingOneAtATime(t *testing.T) {
	const a, b = "file:///vendor/a/bootstrap.php", "file:///vendor/a/bootstrap80.php"
	src := `<?php function polyfilled() {} class Shared {}`
	const c, other = "file:///vendor/b/Other.php", `<?php class Other {}`

	for _, from := range []SymbolSource{SourceVendor, SourceProject} {
		single := NewIndex()
		for _, p := range []*PreparedFile{
			single.PrepareFile(a, src, from), single.PrepareFile(b, src, from),
			single.PrepareFile(a, src, from), single.PrepareFile(c, other, from),
		} {
			single.CommitFile(p)
		}

		batched := NewIndex()
		batched.CommitFiles([]*PreparedFile{
			batched.PrepareFile(a, src, from), batched.PrepareFile(b, src, from), nil,
			batched.PrepareFile(a, src, from), batched.PrepareFile(c, other, from),
		})

		for _, fqn := range []string{"polyfilled", "Shared", "Other"} {
			want, got := single.Lookup(fqn), batched.Lookup(fqn)
			if want == nil || got == nil {
				t.Fatalf("source %v: %s not indexed", from, fqn)
			}
			if want.URI != got.URI {
				t.Errorf("source %v: %s resolves to %s, want %s", from, fqn, got.URI, want.URI)
			}
		}
		if from == SourceProject {
			if _, _, ok := batched.IndexedParse(c, other); !ok {
				t.Errorf("a project file committed in a batch keeps no parse")
			}
		}
	}
	NewIndex().CommitFiles(nil)
}
