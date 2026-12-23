package wordpress

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/parser/ast"
	phpparser "github.com/Tusk-PHP/parser/parser"
	"github.com/Tusk-PHP/parser/token"
)

const (
	coreHooksURI   = "file:///site/wp-includes/post.php"
	pluginHooksURI = "file:///site/wp-content/plugins/shop/shop.php"
)

const coreHooks = `<?php
function wp_insert_post($post, $update) {
    /**
     * Fires once a post has been saved.
     *
     * @param int $post_id Post ID.
     */
    do_action( 'save_post', $post->ID, $post, $update );

    /** Fires for one type of post. */
    do_action( "save_post_{$post->post_type}", $post->ID );
    do_action( 'save_' . $post->post_type, $post->ID );
    /** Filters the title. */
    $title = apply_filters( 'the_title', apply_filters( 'raw_title', $post->title ) );
    /** Filters the arguments. */
    if ( apply_filters_ref_array( 'post_args', array( &$post ) ) ) {
        do_action_ref_array( 'post_ready', array( $post ) );
    }
    return $title;
}
`

const pluginHooks = `<?php
namespace Shop;
\add_action( 'save_post', 'shop_save', 10, 2 );
add_filter( hook_name: 'the_title', callback: fn( $title ) => $title );
if ( has_action( 'save_post' ) ) { remove_action( 'save_post', 'shop_save' ); }
/** This action is documented in wp-includes/post.php */
do_action( 'save_post', 1, null, false );
/** Fires in the shop. */
apply_filters_deprecated( 'shop_old', array( 1 ), '2.0', 'shop_new' );
$this->add_action( 'not_a_hook', 'x' );
Loader::do_action( 'not_a_hook' );
do_action( $dynamic );
do_action();
do_action( '' );
do_action( ...$args );
do_action( 'esc\\\\aped' );
`

func hooksOf(files map[string]string) *Hooks {
	h := NewHooks()
	for uri, src := range files {
		h.IndexFile(uri, src, nil)
	}
	return h
}

func siteHooks() *Hooks {
	return hooksOf(map[string]string{coreHooksURI: coreHooks, pluginHooksURI: pluginHooks})
}

func places(calls []HookCall) string {
	var out []string
	for _, c := range calls {
		file := c.URI[strings.LastIndex(c.URI, "/")+1:]
		out = append(out, fmt.Sprintf("%s:%d:%d-%d", file, c.Range.Start.Line+1, c.Range.Start.Character, c.Range.End.Character))
	}
	return strings.Join(out, " ")
}

func TestHookCallsAreIndexedByName(t *testing.T) {
	h := siteHooks()
	for name, want := range map[string]string{
		"save_post":   "shop.php:3:14-23 shop.php:5:18-27 shop.php:5:51-60 shop.php:7:12-21 post.php:8:16-25",
		"the_title":   "shop.php:4:24-33 post.php:14:29-38",
		"raw_title":   "post.php:14:57-66",
		"post_args":   "post.php:16:35-44",
		"post_ready":  "post.php:17:30-40",
		"shop_old":    "shop.php:9:27-35",
		"not_a_hook":  "",
		"save_":       "",
		"save_post_":  "",
		"":            "",
		`esc\aped`:    "", // where it's written isn't where it's read
		"Save_Post":   "", // hook names are case-sensitive
		"shop_unused": "",
	} {
		if got := places(h.Calls(name)); got != want {
			t.Errorf("Calls(%q) = %q, want %q", name, got, want)
		}
	}
}

// The call that stands for a hook is the documented one, in WordPress's own
// files when several are.
func TestHookFiredPrefersTheDocumentedCall(t *testing.T) {
	const early = "file:///site/a.php"
	h := hooksOf(map[string]string{
		coreHooksURI:   coreHooks,
		pluginHooksURI: pluginHooks,
		early: `<?php
/** Fires the theme's own way. */
do_action( 'save_post' );
do_action( 'only_here' );
add_action( 'never_fired', 'x' );
`,
	})
	for name, want := range map[string]string{
		"save_post": "post.php:8:16-25",
		"only_here": "a.php:4:12-21",
		"shop_old":  "shop.php:9:27-35",
	} {
		call, ok := h.Fired(name)
		if !ok || places([]HookCall{call}) != want {
			t.Errorf("Fired(%q) = %q, %v, want %q", name, places([]HookCall{call}), ok, want)
		}
	}
	for _, name := range []string{"never_fired", "unknown"} {
		if call, ok := h.Fired(name); ok {
			t.Errorf("Fired(%q) = %+v, want none", name, call)
		}
	}
}

func TestHookCallDocumentation(t *testing.T) {
	h := siteHooks()
	for name, want := range map[string]string{
		"save_post":  "Fires once a post has been saved.",
		"the_title":  "Filters the title.",
		"post_args":  "Filters the arguments.",
		"shop_old":   "Fires in the shop.",
		"raw_title":  "", // the docblock is the outer call's
		"post_ready": "", // the docblock is the if's
	} {
		call, ok := h.Fired(name)
		if !ok {
			t.Errorf("%s isn't fired", name)
			continue
		}
		src := coreHooks
		if call.URI == pluginHooksURI {
			src = pluginHooks
		}
		doc := call.Doc(src)
		if want == "" && doc != "" || !strings.Contains(doc, want) {
			t.Errorf("%s: doc = %q, want %q", name, doc, want)
		}
		if text := call.Text(src); !strings.Contains(text, name) || !strings.HasSuffix(text, ")") {
			t.Errorf("%s: text = %q", name, text)
		}
		// The file changed on disk since it was read.
		if doc, text := call.Doc("<?php\n"), call.Text("<?php\n"); doc != "" || text != "" {
			t.Errorf("%s: read %q and %q from another text", name, doc, text)
		}
	}
}

// A docblock before a closure's statement isn't the one of the call after it.
func TestHookDocumentationStaysInItsStatement(t *testing.T) {
	const uri = "file:///site/x.php"
	src := `<?php
run( function () {
    /** About the closure's work. */
    work();
}, apply_filters( 'after_closure', 1 ) );
/** About something else. */
other();
do_action( 'plain' );
return array(
    /** Filters one value. */
    'a' => apply_filters( 'in_array', 1 ),
    'b' => apply_filters( 'next_item', 1 ),
);
$x = [ /** About the item. */ 1 ] + apply_filters( 'after_array', 1 );
`
	h := hooksOf(map[string]string{uri: src})
	for name, want := range map[string]string{"after_closure": "", "plain": "", "next_item": "", "after_array": "", "in_array": "/** Filters one value. */"} {
		call, ok := h.Fired(name)
		if !ok || call.Doc(src) != want {
			t.Errorf("%s: doc = %q, %v, want %q", name, call.Doc(src), ok, want)
		}
	}
}

func TestHookNamesStartingWith(t *testing.T) {
	h := hooksOf(map[string]string{coreHooksURI: coreHooks, pluginHooksURI: pluginHooks,
		"file:///site/both.php": "<?php do_action( 'post_args' ); add_action( 'post_listened', 'x' );"})
	names := func(prefix string) string {
		var out []string
		for _, n := range h.StartingWith(prefix) {
			kind := ""
			if n.Action {
				kind += "a"
			}
			if n.Filter {
				kind += "f"
			}
			if n.Deprecated {
				kind += "d"
			}
			out = append(out, n.Name+":"+kind)
		}
		return strings.Join(out, " ")
	}
	for prefix, want := range map[string]string{
		"":     "post_args:af post_ready:a raw_title:f save_post:a shop_old:fd the_title:f",
		"post": "post_args:af post_ready:a",
		"zzz":  "",
	} {
		if got := names(prefix); got != want {
			t.Errorf("StartingWith(%q) = %q, want %q", prefix, got, want)
		}
	}
	h.IndexFile(coreHooksURI, "", nil)
	if got := names(""); got != "post_args:a save_post:a shop_old:fd" {
		t.Errorf("after core was removed: %q", got)
	}
}

func TestHooksFollowEdits(t *testing.T) {
	h := siteHooks()
	src := strings.Replace(pluginHooks, "'shop_old'", "'shop_renamed'", 1)
	if !h.IndexFile(pluginHooksURI, src, parser.ParseFile(src, token.Latest)) {
		t.Error("IndexFile reports no hooks in a file with some")
	}
	if got := places(h.Calls("shop_old")); got != "" {
		t.Errorf("shop_old after its rename: %q", got)
	}
	if got := places(h.Calls("shop_renamed")); got != "shop.php:9:27-39" {
		t.Errorf("shop_renamed: %q", got)
	}
	if h.IndexFile(pluginHooksURI, "", nil) {
		t.Error("IndexFile reports hooks in an empty file")
	}
	if got := places(h.Calls("save_post")); got != "post.php:8:16-25" {
		t.Errorf("save_post after the plugin was removed: %q", got)
	}
}

// Outside WordPress there is no index: nothing is known or kept.
func TestNilHooks(t *testing.T) {
	var h *Hooks
	if h.IndexFile(coreHooksURI, coreHooks, nil) || h.Calls("save_post") != nil || h.StartingWith("") != nil {
		t.Error("a nil index knows hooks")
	}
	if _, ok := h.Fired("save_post"); ok {
		t.Error("a nil index knows who fires a hook")
	}
	if _, ok := h.NameArg(ast.CallArg{Function: "do_action", Value: ast.ArgString, Text: "save_post"}); ok {
		t.Error("a nil index recognizes a hook name")
	}
}

func TestHookNameArg(t *testing.T) {
	h := NewHooks()
	for code, want := range map[string]string{
		`add_action('in|it', 'x');`:                      "init in",
		`\ADD_FILTER("in|it", 'x');`:                     "init in",
		`do_action_ref_array('|');`:                      " ",
		`did_action('in|it');`:                           "init in",
		`add_action(callback: 'x', hook_name: 'in|it');`: "init in",
		`add_action(callback: 'in|it', hook_name: 'x');`: "",
		`add_action('init', 'x|');`:                      "",
		`add_action("in|it_{$x}", 'x');`:                 " in", // it can be completed, but names no hook
		`add_action("it_{$x}in|", 'x');`:                 "",
		`add_action('in|it_' . $x, 'x');`:                "",
		`add_action(['in|it'], 'x');`:                    "",
		`add_action(IN|IT, 'x');`:                        "",
		`$x->add_action('in|it');`:                       "",
		`X::add_action('in|it');`:                        "",
		`new add_action('in|it');`:                       "",
		`strlen('in|it');`:                               "",
		`add_action(strlen('in|it'), 'x');`:              "",
	} {
		src := "<?php\n" + code
		off := strings.Index(src, "|")
		src = src[:off] + src[off+1:]
		got := ""
		if arg, ok := ast.CallArgAt(phpparser.Parse(src, token.Latest), src, uint32(off)); ok {
			if name, ok := h.NameArg(arg); ok {
				got = name.Name + " " + name.Partial
			}
		}
		if got != want {
			t.Errorf("%s: %q, want %q", code, got, want)
		}
	}
}
