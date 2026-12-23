package session

import (
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/protocol"
)

// A hook's name completes, shows its documentation and leads to the call that
// fires it, in a WordPress project only.
func TestWordPressHookNames(t *testing.T) {
	const core, plugin = "file:///wp/wp-includes/post.php", "file:///plugin/plugin.php"
	src := "<?php\nadd_action( 'save_post', 'acme_save' );\n"
	for _, framework := range []string{"wordpress", "laravel"} {
		s := wordpressSession(t, framework)
		s.ws.IndexFile(core, "<?php\n/** Fires once a post has been saved. */\ndo_action( 'save_post', 1 );\n")
		s.ws.IndexFile(plugin, src)
		known := framework == "wordpress"
		pos := position(t, src, "save_post", false)

		hover := s.Hover().GetHover(plugin, src, pos)
		if got := hover != nil && strings.Contains(hover.Contents.Value, "Fires once a post has been saved."); got != known {
			t.Errorf("%s: hover = %+v", framework, hover)
		}
		loc := s.Analyzer().FindDefinition(plugin, src, pos)
		if got := loc != nil && loc.URI == core; got != known {
			t.Errorf("%s: definition = %+v", framework, loc)
		}
		if refs := s.Analyzer().FindReferences(plugin, src, pos); (len(refs) == 2) != known {
			t.Errorf("%s: references = %+v", framework, refs)
		}
		items := s.Completion().GetCompletions(plugin, src, position(t, src, "'save", true))
		if got := slices.ContainsFunc(items, func(it protocol.CompletionItem) bool { return it.Label == "save_post" }); got != known {
			t.Errorf("%s: completion = %+v", framework, items)
		}
	}
}

// A callback's untyped parameter takes what the hook passes, so its members
// complete, and follows an edit to the call that fires the hook.
func TestWordPressHookCallbackParameters(t *testing.T) {
	const core, plugin = "file:///wp/wp-includes/post.php", "file:///plugin/plugin.php"
	s := wordpressSession(t, "wordpress")
	fires := func(class string) {
		s.ws.IndexFile(core, "<?php\nclass Post { public function publish() {} }\nclass Page { public function nest() {} }\n/**\n * Fires.\n *\n * @param "+class+" $post It.\n */\ndo_action( 'save_post', $post );\n")
	}
	complete := func(src string) []string {
		s.ws.IndexFile(plugin, src)
		var labels []string
		for _, it := range s.Completion().GetCompletions(plugin, src, position(t, src, "$p->", true)) {
			labels = append(labels, it.Label)
		}
		return labels
	}
	for _, src := range []string{
		"<?php\nadd_action( 'save_post', function ( $p ) {\n    $p->\n} );\n",
		"<?php\nadd_action( 'save_post', 'acme_save' );\nfunction acme_save( $p ) {\n    $p->\n}\n",
		"<?php\nclass Acme {\n    function hooks() { add_action( 'save_post', [ $this, 'save' ] ); }\n    function save( $p ) {\n        $p->\n    }\n}\n",
	} {
		fires("Post")
		if got := complete(src); !slices.Contains(got, "publish") {
			t.Errorf("%s\noffered %v, want publish", src, got)
		}
		fires("Page")
		if got := complete(src); !slices.Contains(got, "nest") || slices.Contains(got, "publish") {
			t.Errorf("%s\nafter the edit offered %v, want nest", src, got)
		}
	}
}
