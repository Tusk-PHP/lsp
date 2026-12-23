package symbols

import "testing"

func TestPreparedFileParse(t *testing.T) {
	idx := NewIndex()
	const src = "<?php\nfunction a() {}\n"
	if file := idx.PrepareFile("file:///a.php", src, SourceProject).File(); file == nil || file.Tree == nil || len(file.Functions) != 1 {
		t.Errorf("project file: %+v, want its one function", file)
	}
	if file := idx.PrepareFile("file:///vendor/a.php", src, SourceVendor).File(); file != nil {
		t.Error("a vendor file keeps its parse")
	}
	idx.IndexFile("file:///b.php", src)
	if file := idx.PrepareFile("file:///b.php", src, SourceProject).File(); file != nil {
		t.Error("a file indexed with this text already gives a parse")
	}
}

func TestAnswersChanged(t *testing.T) {
	idx := NewIndex()
	before := idx.Generation()
	idx.AnswersChanged()
	if idx.Generation() == before {
		t.Error("the generation didn't change")
	}
}
