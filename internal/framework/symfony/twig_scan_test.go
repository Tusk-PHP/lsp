package symfony

import (
	"strings"
	"testing"
)

// describeTags writes each tag as its tokens' texts, `!` before one that
// isn't closed.
func describeTags(src string) string {
	var out []string
	scanTwig(src, func(tag twigTag) bool {
		var b strings.Builder
		if !tag.closed {
			b.WriteString("!")
		}
		if tag.block {
			b.WriteString("%")
		}
		for i := range tag.toks {
			if i > 0 {
				b.WriteString(" ")
			}
			b.WriteString(tag.text(i))
		}
		out = append(out, b.String())
		return true
	})
	return strings.Join(out, " | ")
}

func TestScanTwig(t *testing.T) {
	tests := []struct{ name, src, want string }{
		{"text", "no tags { here } %}", ""},
		{"print and block", "<p>{{ product.name }}</p>{% if a %}", "product . name | %if a"},
		{"trim markers", "{{- a -}}{%~ if b ~%}{{ c ~ d }}", "a | %if b | c ~ d"},
		{"operators", "{{ a ?? b == c => d..e ?. f }}", "a ?? b == c => d .. e ?. f"},
		{"numbers", "{{ 1.5 + 1..3 }}", "1.5 + 1 .. 3"},
		{"strings", `{{ 'it\'s }}' ~ "a" }}`, `'it\'s }}' ~ "a"`},
		{"a string over two lines", "{{ 'a\nb'|trans }}", "'a\nb' | trans"},
		{"hashes", "{{ f({a: {b: 1}}) }}{{ x }}", "f ( { a : { b : 1 } } ) | x"},
		{"a comment", "{# {{ no }} #}{{ yes }}", "yes"},
		{"an unclosed comment", "{# {{ no }}", ""},
		{"an inline comment", "{{ a # it's\n + b }}", "a + b"},
		{"an inline comment to the end", "{{ a # b", "!a"},
		{"verbatim", "{% verbatim %}{{ no }}{% endverbatim %}{{ yes }}", "%verbatim | %endverbatim | yes"},
		{"unclosed verbatim", "{% raw %}{{ no }}", "%raw"},
		{"half typed before another tag", "{{ product.\n<p>{{ x }}</p>", "!product . < p > | x"},
		{"half typed at the end", "{{ product.", "!product ."},
		{"an unclosed string", "{{ 'abc }}\n{{ x }} don't", "!'abc }} | x"},
		{"an unclosed string at the end", "{{ 'abc", "!'abc"},
		{"nothing typed", "{{", "!"},
		{"other bytes", "{{ é ; a }}", "é ; a"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := describeTags(tt.src); got != tt.want {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}
}

func TestScanTwigStops(t *testing.T) {
	n := 0
	scanTwig("{{ a }}{{ b }}", func(twigTag) bool { n++; return false })
	if n != 1 {
		t.Errorf("visited %d tags after being told to stop", n)
	}
}

// Whatever is typed, scanning ends and tokens stay inside the source.
func FuzzScanTwig(f *testing.F) {
	for _, seed := range []string{"{{ a.b }}", "{% for x in y %}", "{{ '", "{% verbatim", "{#", "{{-", "{{ \"\\", "{{ #"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, src string) {
		last := 0
		scanTwig(src, func(tag twigTag) bool {
			if tag.start < last || tag.end < tag.start || tag.end > len(src) {
				t.Fatalf("tag %d-%d after %d in %d bytes", tag.start, tag.end, last, len(src))
			}
			last = tag.start
			for _, tok := range tag.toks {
				if tok.start < last || tok.end <= tok.start || tok.end > len(src) {
					t.Fatalf("token %d-%d after %d in %d bytes", tok.start, tok.end, last, len(src))
				}
				last = tok.end
			}
			return true
		})
	})
}
