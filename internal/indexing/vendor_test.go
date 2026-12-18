package indexing

import "testing"

func TestVendorFiles(t *testing.T) {
	var v VendorFiles
	if v.Has("file:///vendor/a.php") {
		t.Error("an empty set holds nothing")
	}
	first := map[string]struct{}{"file:///vendor/a.php": {}}
	if previous := v.Replace(first); previous != nil {
		t.Errorf("the first Replace returns nil, got %v", previous)
	}
	if !v.Has("file:///vendor/a.php") || v.Has("file:///vendor/b.php") {
		t.Error("Has reports the files of the current set")
	}
	previous := v.Replace(map[string]struct{}{"file:///vendor/b.php": {}})
	if _, ok := previous["file:///vendor/a.php"]; !ok || len(previous) != 1 {
		t.Errorf("Replace returns the set it replaces, got %v", previous)
	}
	if v.Has("file:///vendor/a.php") || !v.Has("file:///vendor/b.php") {
		t.Error("the new set replaces the old one")
	}
}
