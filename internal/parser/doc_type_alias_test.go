package parser

import (
	"slices"
	"testing"
)

func TestTypeAliasTagsTypeStartsAfterTheEqualsSign(t *testing.T) {
	for value, want := range map[string][]string{
		"Map array<int, Foo>":   {"array<int, Foo>"},
		"Map = array<int, Foo>": {"array<int, Foo>"},
		"Map= Foo|Bar the rest": {"Foo|Bar"},
		"Map=Foo":               {"Foo"},
		"Map =":                 nil,
		"Map":                   nil,
	} {
		var got []string
		ForEachDocTagType("phpstan-type", value, func(start int, typ string) {
			got = append(got, typ)
			if value[start:start+len(typ)] != typ {
				t.Errorf("%q: %q isn't at %d", value, typ, start)
			}
		})
		if !slices.Equal(got, want) {
			t.Errorf("%q: got %q, want %q", value, got, want)
		}
	}
}
