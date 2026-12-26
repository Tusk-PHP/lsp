package parser

import (
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/parser/token"
)

func TestDocMembersSayWhereEachNameIsWritten(t *testing.T) {
	src := `<?php
/**
 * @property int $width The $width of it
 * @property-read array{
 *     a: int,
 * } $shape
 * @property-write $bare
 * @property int nameless
 * @property
 * @method string getWidth()
 * @method static self make(array $options = [
 *     1,
 * ])
 * @method reset()
 * @method string label
 * @method
 * @phpstan-method int ignored()
 */
class Image {}
/** @method void a() */
interface HasA {}
/** @property int $b */
trait HasB {}
/** Plain. */
class Plain {}
class None {}
`
	file := ParseFile(src, token.Latest)
	lines := strings.Split(src, "\n")
	written := func(members []DocMember) []string {
		var got []string
		for _, m := range members {
			if at := lines[m.Line][m.Col:]; !strings.HasPrefix(at, m.Name) {
				t.Errorf("%s: line %d column %d is %q", m.Name, m.Line, m.Col, at)
			}
			got = append(got, m.Name)
		}
		return got
	}
	want := []string{"$width", "$shape", "$bare", "getWidth", "make", "reset", "label"}
	if got := written(file.Classes[0].DocMembers); !slices.Equal(got, want) {
		t.Errorf("class: got %q, want %q", got, want)
	}
	if got := written(file.Interfaces[0].DocMembers); !slices.Equal(got, []string{"a"}) {
		t.Errorf("interface: got %q", got)
	}
	if got := written(file.Traits[0].DocMembers); !slices.Equal(got, []string{"$b"}) {
		t.Errorf("trait: got %q", got)
	}
	for _, class := range file.Classes[1:] {
		if class.DocMembers != nil {
			t.Errorf("%s: got %v, want none", class.Name, class.DocMembers)
		}
	}
}

func TestDocMembersOfOneLineComments(t *testing.T) {
	for src, col := range map[string]int{
		"<?php /** @method int size() */ class A {}":       22,
		"<?php /** @property ?int $size */ class A {}":     25,
		"<?php /** @method static size() */ class A {}":    25,
		"<?php /** @method static int size() */ class A{}": 29,
	} {
		members := ParseFile(src, token.Latest).Classes[0].DocMembers
		if len(members) != 1 || members[0].Line != 0 || members[0].Col != col {
			t.Errorf("%s: got %+v, want column %d", src, members, col)
		}
	}
}
