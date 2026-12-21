package symbols

import "testing"

func TestIsVendorFile(t *testing.T) {
	idx := NewIndex()
	idx.IndexFileWithSource("file:///app/A.php", "<?php class A {}", SourceProject)
	idx.IndexFileWithSource("file:///vendor/B.php", "<?php class B {}", SourceVendor)
	for uri, want := range map[string]bool{"file:///app/A.php": false, "file:///vendor/B.php": true, "file:///gone.php": false} {
		if got := idx.IsVendorFile(uri); got != want {
			t.Errorf("IsVendorFile(%s) = %v, want %v", uri, got, want)
		}
	}
}
