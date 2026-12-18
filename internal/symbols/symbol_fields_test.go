package symbols

import (
	"testing"
	"unsafe"
)

func TestSymbolStaysSmall(t *testing.T) {
	// 208 bytes is a Go size class: one more byte and every symbol takes 224.
	if size := unsafe.Sizeof(Symbol{}); size > 208 {
		t.Errorf("Symbol is %d bytes; move rarely set fields into symbolMore", size)
	}
}

func TestVisibilityKeywords(t *testing.T) {
	for _, v := range []Visibility{VisibilityNone, VisibilityPublic, VisibilityProtected, VisibilityPrivate} {
		if got := VisibilityOf(v.String()); got != v {
			t.Errorf("VisibilityOf(%q) = %v, want %v", v.String(), got, v)
		}
	}
	if VisibilityOf("PRIVATE") != VisibilityPrivate || VisibilityOf("var") != VisibilityNone {
		t.Error("keywords are read in any case, and anything else is no visibility")
	}
}

func TestSymbolFlags(t *testing.T) {
	sym := &Symbol{Flags: FlagStatic | FlagIf(FlagFinal, true) | FlagIf(FlagAbstract, false)}
	if !sym.IsStatic() || !sym.IsFinal() || sym.IsAbstract() {
		t.Fatalf("flags = %08b", sym.Flags)
	}
	sym.Flags.Set(FlagStatic, false)
	sym.Flags.Set(FlagVirtual, true)
	if sym.IsStatic() || !sym.IsVirtual() || !sym.IsFinal() {
		t.Errorf("flags = %08b", sym.Flags)
	}
}

func TestRarelySetFieldsAreCopiedOnWrite(t *testing.T) {
	original := &Symbol{Name: "run"}
	original.SetValue("1")
	original.SetImplements([]string{"A"})
	copied := *original
	copied.SetValue("2")
	copied.SetAliasOf(original)
	if original.Value() != "1" || original.AliasOf() != nil || copied.Value() != "2" || copied.Implements()[0] != "A" {
		t.Errorf("a copy's change reached the original: %+v %+v", original.more, copied.more)
	}
	copied.SetValue("")
	copied.SetImplements(nil)
	copied.SetAliasOf(nil)
	if copied.more != nil {
		t.Errorf("a symbol with none of the rare fields set keeps %+v", copied.more)
	}
	if (&Symbol{}).Templates() != nil || moreOf(symbolMore{}) != nil {
		t.Error("an empty symbol reads as having no rare fields")
	}
}
