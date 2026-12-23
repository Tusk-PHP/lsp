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
