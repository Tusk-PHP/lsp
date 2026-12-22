package symfony

import (
	"strings"
	"testing"
)

// BenchmarkTwigCompletion measures a request in a long template: the tags
// before the cursor are read, and what the template is passed comes from
// what was worked out before.
func BenchmarkTwigCompletion(b *testing.B) {
	uri, types, r := twigShop(b)
	src, pos := cursor(strings.Repeat("{% for item in related %}{% set p = item.price %}<td>{{ p.amount|round }}</td>{% endfor %}\n", 300) + "{{ product.^ }}")
	b.ReportAllocs()
	for b.Loop() {
		if _, ok := types.CompletionsAt(r, uri, src, pos); !ok {
			b.Fatal("no completions")
		}
	}
}

// BenchmarkTwigDataIndexFile measures what indexing adds for a file that
// names no template, and for one that renders one.
func BenchmarkTwigDataIndexFile(b *testing.B) {
	body := strings.Repeat("    function f() { return $this->find('x', ['a' => 1]); }\n", 200)
	for name, source := range map[string]string{
		"none":   "<?php\nclass C {\n" + body + "}\n",
		"render": "<?php\nclass C {\n" + body + "    function r() { return $this->render('a.html.twig', ['a' => 1]); }\n}\n",
	} {
		b.Run(name, func(b *testing.B) {
			d := NewTwigData()
			b.ReportAllocs()
			for b.Loop() {
				d.IndexFile("file:///C.php", source)
			}
		})
	}
}
