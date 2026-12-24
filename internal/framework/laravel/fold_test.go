package laravel

import (
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/parser/token"
)

func TestContainsFold(t *testing.T) {
	for _, tc := range []struct {
		s, sub string
		want   bool
	}{
		{"ProfileRules", "rules", true},
		{"VALIDATOR", "alidat", true},
		{"rule", "rules", false},
		{"", "rules", false},
		{"ules", "rules", false},
		{"xrule", "rules", false},
		{"// ruleſ", "rules", false}, // ſ folds to s in Unicode, not in PHP
	} {
		if got := containsFold(tc.s, tc.sub); got != tc.want {
			t.Errorf("containsFold(%q, %q) = %v", tc.s, tc.sub, got)
		}
	}
}

// foldMatches finds what a search at every offset would, whichever case the
// letters are in and however the matches lie: apart, side by side, at either
// end, or after a letter it looks for that begins none.
func TestFoldMatches(t *testing.T) {
	for _, lower := range []string{"extend", "extension", "resolver", "esolving", "alidat", "rules", "ee"} {
		upper := strings.ToUpper(lower)
		mixed := upper[:1] + lower[1:]
		for _, s := range []string{
			"", lower, upper, mixed, lower[1:], lower[:len(lower)-1],
			lower + upper + mixed,
			"a" + upper + " b " + lower + "\n",
			strings.Repeat("xXvVuUdDeE", 3) + mixed + strings.Repeat("Xx", 4),
			lower[:len(lower)-1] + lower,
		} {
			var want []int
			for i := range s {
				if strings.HasPrefix(strings.ToLower(s[i:]), lower) {
					want = append(want, i)
				}
			}
			if got := slices.Collect(foldMatches(s, lower)); !slices.Equal(got, want) {
				t.Errorf("foldMatches(%q, %q) = %v, want %v", s, lower, got, want)
			}
		}
	}
}

func TestMentionsExtend(t *testing.T) {
	for src, want := range map[string]bool{
		"":                                    false,
		"class A extends B {}":                false,
		"class A EXTENDS B {}":                false,
		"Validator::extend('a', $f);":         true,
		"Validator::EXTEND('a', $f);":         true,
		"$v->extendImplicit('a', $f);":        true,
		"class A extends B { } // extend":     true,
		"class A extends B { } class C exten": false,
	} {
		if got := mentionsExtend(src); got != want {
			t.Errorf("mentionsExtend(%q) = %v, want %v", src, got, want)
		}
	}
}

// Every file of vendor/ is asked this once while a Laravel app is indexed, and
// nearly none registers a rule.
func BenchmarkNamesValidatorExtension(b *testing.B) {
	src := "<?php\nnamespace App;\n\nclass Report extends Model\n{\n" +
		strings.Repeat("    /** Get the user's full name. */\n    public function fullName(): string\n    {\n        return $this->firstName.' '.$this->lastName;\n    }\n\n", 80) + "}\n"
	b.SetBytes(int64(len(src)))
	b.ReportAllocs()
	for b.Loop() {
		if namesValidatorExtension(src, token.Latest) {
			b.Fatal("found an extension")
		}
	}
}
