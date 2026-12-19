package symbols

import (
	"slices"
	"testing"
)

func fqnsOf(syms []*Symbol) []string {
	out := make([]string, len(syms))
	for i, s := range syms {
		out[i] = s.FQN
	}
	return out
}

func subtypesIndex() *Index {
	idx := NewIndex()
	idx.IndexFileWithSource("file:///vendor/contracts.php", `<?php
namespace Lib;
interface Action {}
interface GetAction extends Action {}
abstract class BaseAction implements Action {}
trait Greets { public function hi() {} }
`, SourceVendor)
	idx.IndexFile("file:///app/actions.php", `<?php
namespace App;
use Lib\Action;
use Lib\GetAction;
use Lib\BaseAction;
use Lib\Greets;
class Show implements GetAction {}
class ShowJson extends Show {}
class Edit extends BaseAction {}
class EditInline extends Edit {}
trait Polite { use Greets; }
class Greeter { use Polite; }
class LoudGreeter extends Greeter {}
enum Kind implements Action { case A; }
`)
	return idx
}

func TestGetImplementorsFollowsSubInterfacesAndSubclasses(t *testing.T) {
	idx := subtypesIndex()
	got := fqnsOf(idx.GetImplementors(`Lib\Action`))
	want := []string{`Lib\BaseAction`, `App\Kind`, `App\Show`, `App\Edit`, `App\EditInline`, `App\ShowJson`}
	if !slices.Equal(got, want) {
		t.Errorf("GetImplementors = %v, want %v", got, want)
	}
	if got := fqnsOf(idx.GetImplementors(`App\Show`)); len(got) != 0 {
		t.Errorf("a class has no implementors, got %v", got)
	}
}

func TestGetDescendantsWalksTheChain(t *testing.T) {
	idx := subtypesIndex()
	if got, want := fqnsOf(idx.GetDescendants(`Lib\BaseAction`)), []string{`App\Edit`, `App\EditInline`}; !slices.Equal(got, want) {
		t.Errorf("GetDescendants = %v, want %v", got, want)
	}
	// Parent names match regardless of case, as in PHP.
	if got := fqnsOf(idx.GetDescendants(`lib\baseaction`)); len(got) != 2 {
		t.Errorf("case-insensitive GetDescendants = %v", got)
	}
}

func TestTraitUsersThroughTraits(t *testing.T) {
	idx := subtypesIndex()
	if got, want := fqnsOf(idx.TraitUsers(`Lib\Greets`)), []string{`App\Greeter`}; !slices.Equal(got, want) {
		t.Errorf("TraitUsers(Greets) = %v, want %v", got, want)
	}
	if got, want := fqnsOf(idx.TraitUsers(`App\Polite`)), []string{`App\Greeter`}; !slices.Equal(got, want) {
		t.Errorf("TraitUsers(Polite) = %v, want %v", got, want)
	}
}

func TestSubtypeWalksFollowEditsAndRemovals(t *testing.T) {
	idx := subtypesIndex()
	idx.IndexFile("file:///app/actions.php", `<?php
namespace App;
use Lib\BaseAction;
class Edit extends BaseAction {}
class Show {}
class Greeter {}
`)
	if got, want := fqnsOf(idx.GetImplementors(`Lib\Action`)), []string{`Lib\BaseAction`, `App\Edit`}; !slices.Equal(got, want) {
		t.Errorf("after edit GetImplementors = %v, want %v", got, want)
	}
	if got := idx.TraitUsers(`Lib\Greets`); len(got) != 0 {
		t.Errorf("after edit TraitUsers = %v", fqnsOf(got))
	}
	idx.RemoveFile("file:///app/actions.php")
	if got := idx.GetDescendants(`Lib\BaseAction`); len(got) != 0 {
		t.Errorf("after removal GetDescendants = %v", fqnsOf(got))
	}
	if got, want := fqnsOf(idx.GetImplementors(`Lib\Action`)), []string{`Lib\BaseAction`}; !slices.Equal(got, want) {
		t.Errorf("after removal GetImplementors = %v, want %v", got, want)
	}
}

func TestSubtypeWalksEndOnCycles(t *testing.T) {
	idx := NewIndex()
	idx.IndexFile("file:///cycle.php", `<?php
class A extends B {}
class B extends A {}
interface I extends J {}
interface J extends I {}
class C implements I {}
trait T { use U; }
trait U { use T; }
`)
	if got := fqnsOf(idx.GetDescendants("A")); !slices.Equal(got, []string{"B"}) {
		t.Errorf("GetDescendants(A) = %v", got)
	}
	if got := fqnsOf(idx.GetImplementors("J")); !slices.Equal(got, []string{"C"}) {
		t.Errorf("GetImplementors(J) = %v", got)
	}
	if got := idx.TraitUsers("T"); len(got) != 0 {
		t.Errorf("TraitUsers(T) = %v", fqnsOf(got))
	}
}
