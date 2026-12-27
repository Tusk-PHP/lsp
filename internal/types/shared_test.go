package types

import (
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"
)

func TestShareGivesOneTypePerText(t *testing.T) {
	a := Share("array<int, User>")
	b := Share(strings.Join([]string{"array<int", "User>"}, ", "))
	if a != b {
		t.Error("the same text gives two types")
	}
	if a == Share("array<int,User>") {
		t.Error("types written differently are the same one")
	}
	if a.Text() != "array<int, User>" {
		t.Errorf("text is %q", a.Text())
	}
}

func TestSharedTypeIsParsedOnce(t *testing.T) {
	s := Share("?Collection<int, Foo|Bar>")
	expr := s.Expr()
	if expr.Kind != TypeKindGeneric || !expr.Nullable || len(expr.Params) != 2 || len(expr.Params[1].Types) != 2 {
		t.Fatalf("parsed as %#v", expr)
	}
	if s.Expr() != expr {
		t.Error("a second read parsed it again")
	}
}

func TestNoType(t *testing.T) {
	if s := Share(""); s != nil {
		t.Errorf("no text gives %v", s)
	}
	var none *Shared
	if none.Text() != "" || none.Expr().String() != "" || none.Expr().Kind != TypeKindNamed {
		t.Errorf("no type reads as %q, %#v", none.Text(), none.Expr())
	}
}

// A type cut out of a file's source doesn't keep the source.
func TestSharedTypeDropsTheTextItWasCutFrom(t *testing.T) {
	freed := make(chan struct{})
	source := new([1 << 20]byte)
	runtime.AddCleanup(source, func(struct{}) { close(freed) }, struct{}{})
	s := shareFrom(source)
	source = nil
	if !collected(freed) {
		t.Error("the source is still in memory")
	}
	runtime.KeepAlive(s)
}

func shareFrom(source *[1 << 20]byte) *Shared {
	copy(source[:], "CutFromASource and the rest of the file")
	return Share(unsafe.String(&source[0], len("CutFromASource")))
}

func collected(freed <-chan struct{}) bool {
	for range 200 {
		runtime.GC()
		select {
		case <-freed:
			return true
		case <-time.After(5 * time.Millisecond):
		}
	}
	return false
}

func TestUnusedSharedTypeIsForgotten(t *testing.T) {
	const text = "array<int, OnlyInTestUnusedSharedTypeIsForgotten>"
	Share(text)
	deadline := time.Now().Add(5 * time.Second)
	for isShared(text) {
		if time.Now().After(deadline) {
			t.Fatal("a type nobody holds stays in the table")
		}
		runtime.GC()
		time.Sleep(time.Millisecond)
	}
}

func TestShareFromManyGoroutines(t *testing.T) {
	var wg sync.WaitGroup
	got := make([]*Shared, 32)
	for i := range got {
		wg.Go(func() {
			got[i] = Share("iterable<string, Racy>")
			if got[i].Expr().Params[1].Name != "Racy" {
				t.Error("a type read while it is parsed is incomplete")
			}
		})
	}
	wg.Wait()
	for _, s := range got {
		if s != got[0] || s.Expr() != got[0].Expr() {
			t.Fatal("goroutines hold different types for one text")
		}
	}
}

func BenchmarkShare(b *testing.B) {
	held := Share(`Illuminate\Database\Eloquent\Collection<int, App\Models\User>`)
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if Share(`Illuminate\Database\Eloquent\Collection<int, App\Models\User>`) != held {
				b.Error("another type")
			}
		}
	})
}

func isShared(text string) bool {
	t := shardOf(text)
	t.mu.RLock()
	defer t.mu.RUnlock()
	_, ok := t.types[text]
	return ok
}
