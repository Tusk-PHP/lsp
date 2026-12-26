package symbols

import (
	"slices"
	"testing"
)

func classesIndex() *Index {
	idx := NewIndex()
	idx.IndexFile("file:///classes.php", `<?php
namespace App;
class Base { function shared() {} }
class Box extends Base { function open() {} }
class Bag extends Base { function open() {} function fill() {} }
`)
	return idx
}

func TestMembersOfClassesListsWhatTheyShareOnce(t *testing.T) {
	idx := classesIndex()
	for _, c := range []struct{ classes, want []string }{
		{nil, nil},
		{[]string{`App\Box`}, []string{`App\Box::open`, `App\Base::shared`}},
		{[]string{`App\Box`, `App\Bag`}, []string{`App\Box::open`, `App\Base::shared`, `App\Bag::open`, `App\Bag::fill`}},
		{[]string{`App\Nope`, `App\Base`}, []string{`App\Base::shared`}},
		// A name is one class: a joined one is nobody's.
		{[]string{`App\Box|App\Bag`}, nil},
	} {
		var got []string
		for _, m := range idx.MembersOfClasses(c.classes) {
			got = append(got, m.FQN)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%v: got %v, want %v", c.classes, got, c.want)
		}
	}
}

func TestAnySubtypeOf(t *testing.T) {
	idx := classesIndex()
	for _, c := range []struct {
		idx              *Index
		classes, parents []string
		want             bool
	}{
		{idx, []string{`App\Box`}, []string{`App\Base`}, true},
		{idx, []string{`\App\Box`}, []string{`App\Base`}, true},
		{idx, []string{"int", `App\Box`}, []string{"X", `App\Base`}, true},
		{idx, []string{`App\Base`}, []string{`App\Box`}, false},
		{idx, []string{"", `\`}, []string{`App\Base`, ""}, false},
		{idx, nil, []string{`App\Base`}, false},
		{idx, []string{`App\Box`}, nil, false},
		{nil, []string{`\App\Base`}, []string{`app\base`}, true},
		{nil, []string{`App\Box`}, []string{`App\Base`}, false},
	} {
		if got := c.idx.AnySubtypeOf(c.classes, c.parents...); got != c.want {
			t.Errorf("AnySubtypeOf(%q, %q) = %v with an index: %v", c.classes, c.parents, got, c.idx != nil)
		}
	}
}
