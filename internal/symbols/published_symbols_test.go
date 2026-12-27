package symbols

import (
	"fmt"
	"sync"
	"testing"
)

// A class Lookup returned is read without the index's lock, so adding,
// refining or removing its members must leave that copy as it was (#726).
func TestMemberChangesLeaveAClassReadersHoldAlone(t *testing.T) {
	idx := NewIndex()
	const uri = "file:///app/Models/Post.php"
	idx.IndexFileWithSource(uri, "<?php\nnamespace App\\Models;\nclass Post { public $title; }\n", SourceProject)
	const post = `App\Models\Post`

	held := idx.Lookup(post)
	idx.AddVirtualMember(post, &Symbol{Name: "$body", FQN: post + "::$body", Kind: KindProperty, URI: uri, Flags: FlagVirtual})
	if len(held.Children) != 1 {
		t.Errorf("AddVirtualMember changed a class a reader holds: %d members, want 1", len(held.Children))
	}
	if got := memberNames(idx, post); got["$body"] != 1 {
		t.Errorf("Lookup after AddVirtualMember lists $body %d times, want 1", got["$body"])
	}

	held = idx.Lookup(post)
	idx.RefineProperty(post+"::$body", "string", false)
	if body := held.Children[1]; body.Type != nil {
		t.Errorf("RefineProperty changed a class a reader holds: $body is %q", body.Type.Text())
	}
	if body := idx.Lookup(post + "::$body"); body == nil || body.Type.Text() != "string" {
		t.Errorf("Lookup after RefineProperty: $body is %+v, want type string", body)
	}

	held = idx.Lookup(post)
	idx.RemoveVirtualMember(post + "::$body")
	if len(held.Children) != 2 {
		t.Errorf("RemoveVirtualMember changed a class a reader holds: %d members, want 2", len(held.Children))
	}
	if got := memberNames(idx, post); got["$body"] != 0 {
		t.Errorf("Lookup after RemoveVirtualMember still lists $body")
	}
	if fileSyms := idx.fileSymbols[uri]; len(fileSyms) == 0 || fileSyms[0] != idx.Lookup(post) {
		t.Error("the file's symbols don't list the class Lookup returns")
	}
}

// An IDE helper's @property for a class another file declares, and dropping
// the helper again, leave the class a reader holds alone.
func TestIDEHelperMembersLeaveAClassReadersHoldAlone(t *testing.T) {
	idx := NewIndex()
	idx.IndexFileWithSource("file:///app/Models/Post.php", "<?php\nnamespace App\\Models;\nclass Post { public $title; }\n", SourceProject)
	const post = `App\Models\Post`
	const helper = "file:///_ide_helper_models.php"

	held := idx.Lookup(post)
	idx.IndexIDEHelperFile(helper, "<?php\nnamespace App\\Models;\n/**\n * @property int $id\n * @phpstan-type Row array{id: int}\n */\nclass Post {}\n")
	if len(held.Children) != 1 || held.TypeAliases()["Row"].Name != "" {
		t.Errorf("the IDE helper changed a class a reader holds: %d members, aliases %v", len(held.Children), held.TypeAliases())
	}
	if got := memberNames(idx, post); got["$id"] != 1 {
		t.Errorf("Lookup after the helper lists $id %d times, want 1", got["$id"])
	}
	if idx.Lookup(post).TypeAliases()["Row"].Name != "Row" {
		t.Error("Lookup after the helper doesn't have its @phpstan-type")
	}

	held = idx.Lookup(post)
	idx.RemoveFile(helper)
	if len(held.Children) != 2 {
		t.Errorf("dropping the helper changed a class a reader holds: %d members, want 2", len(held.Children))
	}
	if got := memberNames(idx, post); got["$id"] != 0 {
		t.Error("Lookup after dropping the helper still lists $id")
	}
}

// Under -race: members added and removed while another goroutine reads the
// class's members, as model analysis does while diagnostics run at startup.
func TestVirtualMembersChangeWhileAReaderReadsThem(t *testing.T) {
	idx := NewIndex()
	const uri = "file:///app/Models/Post.php"
	idx.IndexFileWithSource(uri, "<?php\nnamespace App\\Models;\nclass Post { public $title; }\n", SourceProject)
	const post = `App\Models\Post`

	var wg sync.WaitGroup
	done := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-done:
				return
			default:
			}
			if sym := idx.Lookup(post); sym != nil {
				for _, m := range sym.Children {
					_ = m.Name
				}
			}
		}
	}()
	for i := range 200 {
		fqn := fmt.Sprintf("%s::$column%d", post, i)
		idx.AddVirtualMember(post, &Symbol{Name: fmt.Sprintf("$column%d", i), FQN: fqn, Kind: KindProperty, URI: uri, Flags: FlagVirtual})
		idx.RefineProperty(fqn, "int", false)
		if i%3 == 0 {
			idx.RemoveVirtualMember(fqn)
		}
	}
	close(done)
	wg.Wait()
	if got := len(idx.Lookup(post).Children); got != 1+200-67 {
		t.Errorf("Post has %d members, want %d", got, 1+200-67)
	}
}
