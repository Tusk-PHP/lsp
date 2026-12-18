package indexing

import "testing"

func TestBudgetAdmitsUpToTheLimitDuringAWalk(t *testing.T) {
	b := NewBudget(2)
	b.Begin()
	if !b.Admit("a.php") || !b.Admit("b.php") {
		t.Fatal("the first two files fit the budget")
	}
	if !b.Admit("a.php") {
		t.Error("a file already admitted stays admitted")
	}
	if b.Admit("c.php") {
		t.Error("a third file is over the limit")
	}
	if got := b.Finish(); got != 2 {
		t.Errorf("Finish() = %d, want 2", got)
	}
}

func TestBudgetAdmitsALoadedFileOnlyDuringTheWalk(t *testing.T) {
	b := NewBudget(0)
	b.Begin()
	if !b.AdmitLoaded("loaded.php") {
		t.Fatal("a class loader may admit a file before the walk reaches it")
	}
	if !b.Admit("loaded.php") {
		t.Error("the walk then finds it admitted")
	}
	if got := b.Finish(); got != 1 {
		t.Errorf("Finish() = %d, want 1: the loaded file is counted once", got)
	}
	if b.AdmitLoaded("later.php") {
		t.Error("after the walk a class loader admits nothing")
	}
}

func TestBudgetCountsCreatedAndDeletedFilesAfterTheWalk(t *testing.T) {
	b := NewBudget(2)
	b.Begin()
	b.Admit("a.php")
	b.Finish()

	if !b.AdmitCreated("b.php") {
		t.Fatal("a created file takes the free place")
	}
	if b.AdmitCreated("c.php") {
		t.Error("no place is left for another")
	}
	b.Release("a.php")
	if !b.AdmitCreated("c.php") {
		t.Error("a deleted file frees its place")
	}
}

func TestBudgetBeforeTheWalkEnds(t *testing.T) {
	b := NewBudget(1)
	b.Begin()
	if !b.AdmitCreated("new.php") {
		t.Fatal("a file created during the walk is admitted like a walked one")
	}
	b.Release("new.php")
	if !b.Admit("other.php") {
		t.Error("releasing it during the walk frees its place")
	}
	b.Finish()

	b.Begin()
	if !b.Admit("again.php") {
		t.Error("a new walk starts from an empty budget")
	}
}

func TestBudgetRescope(t *testing.T) {
	b := NewBudget(1)
	b.Begin()
	b.Admit("a.php")
	b.Finish()

	b.Rescope(3, 2)
	if !b.AdmitCreated("c.php") {
		t.Error("the new limit leaves one place")
	}
	if b.AdmitCreated("d.php") {
		t.Error("and only one")
	}
}
