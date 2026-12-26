package parser

import (
	"iter"
	"strings"

	"github.com/Tusk-PHP/parser/ast"
)

// DocMember is a member that a @property or @method tag of a class-like's doc
// comment declares, with the 0-based line and byte column its name is at. A
// property's name has its `$`.
type DocMember struct {
	Name string
	Line int
	Col  int
}

// DocMemberNames yields the name of each member that the @property and
// @method tags of a doc comment declare, a property's with its `$`, and its
// offset in the comment.
func DocMemberNames(comment string) iter.Seq2[string, int] {
	return func(yield func(string, int) bool) {
		if !strings.Contains(comment, "@property") && !strings.Contains(comment, "@method") {
			return
		}
		for tag := range DocTags(comment) {
			name, at := docMemberName(tag)
			if name != "" && !yield(name, tag.Offset(at)) {
				return
			}
		}
	}
}

// docMemberName returns the member tag declares, and where in its value.
func docMemberName(tag DocTag) (name string, at int) {
	base, _, ok := docTagBase(tag.Name)
	if !ok {
		return "", 0
	}
	switch base {
	case "property", "property-read", "property-write":
		if p, at := readDocProperty(tag.Value); p.Name != "" {
			return "$" + p.Name, at
		}
	case "method":
		m, at := readDocMethod(tag.Value, nil)
		return m.Name, at
	}
	return "", 0
}

func (b *fileNodeBuilder) docMembers(doc ast.Span) []DocMember {
	var members []DocMember
	for name, offset := range DocMemberNames(b.doc(doc)) {
		line, col := b.position(doc.Start + uint32(offset))
		members = append(members, DocMember{Name: name, Line: line, Col: col})
	}
	return members
}
