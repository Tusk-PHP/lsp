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
