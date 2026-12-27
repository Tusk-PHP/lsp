package lsp

import (
	"strings"
	"testing"

	frameworklaravel "github.com/Tusk-PHP/lsp/internal/framework/laravel"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/resolve"
)

func TestPassedVariablesShowTheirTypes(t *testing.T) {
	vars := []frameworklaravel.TypedVar{
		{Name: "post", Type: resolve.ParseGenericType(`App\Post|null`)},
		{Name: "posts", Type: resolve.ParseGenericType(`array<int, App\Post>`)},
		{Name: "power"},
	}
	const src = "{{ $po"
	details := map[string]string{}
	for _, it := range withViewVarCompletions([]protocol.CompletionItem{{Label: "$post", Detail: "mixed"}}, vars, src, len(src)) {
		details[it.Label] = it.Detail
	}
	for label, want := range map[string]string{"$post": `?App\Post`, "$posts": `array<int, App\Post>`, "$power": "passed to the view"} {
		if details[label] != want {
			t.Errorf("%s is detailed %q, want %q", label, details[label], want)
		}
	}
	f := &folder{}
	if h := f.viewVarHover(nil, vars, "{{ $post }}", 5); h == nil || !strings.Contains(h.Contents.Value, `?App\Post $post`) {
		t.Errorf("hover on $post is %+v", h)
	}
	if h := f.viewVarHover(nil, vars, "{{ $power }}", 5); h == nil || !strings.Contains(h.Contents.Value, "mixed $power") {
		t.Errorf("hover on $power is %+v", h)
	}
}
