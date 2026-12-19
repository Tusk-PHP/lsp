package token

import "testing"

func TestFoldingIsASCIIOnly(t *testing.T) {
	if got := FoldName("Ärger\\FOO"); got != "Ärger\\foo" {
		t.Errorf("FoldName = %q", got)
	}
	if !EqualFold("App\\User", "app\\USER") || EqualFold("Ätna", "ätna") || EqualFold("a", "ab") {
		t.Error("EqualFold folds ASCII letters only")
	}
	if !HasPrefixFold("getUserName", "GETuser") || HasPrefixFold("get", "getter") {
		t.Error("HasPrefixFold")
	}
	var buf [64]byte
	if got := string(FoldKey(&buf, "Foo")); got != "foo" {
		t.Errorf("FoldKey = %q", got)
	}
}
