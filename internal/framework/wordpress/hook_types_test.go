package wordpress

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/token"
)

// hookEngine indexes files and returns an engine that types the parameters of
// their hooks' callbacks.
func hookEngine(files map[string]string) (*resolve.Engine, *HookTypes) {
	idx := symbols.NewIndex()
	hooks := NewHooks()
	for uri, src := range files {
		idx.IndexFile(uri, src)
		hooks.IndexFile(uri, src, nil)
	}
	types := &HookTypes{Hooks: hooks, Index: idx}
	e := resolve.NewEngine(idx)
	e.ClosureParam, e.CallbackParam = types.ClosureParam, types.CallbackParam
	return e, types
}

// typeAt is the type of the variable at the first marker in src.
func typeAt(t *testing.T, e *resolve.Engine, uri, src, marker string) string {
	t.Helper()
	i := strings.Index(src, marker)
	if i < 0 {
		t.Fatalf("no %q in the source", marker)
	}
	name := marker[:1+strings.IndexFunc(marker[1:], func(c rune) bool { return c != '_' && (c < 'a' || c > 'z') })]
	pos := textpos.Position{Line: strings.Count(src[:i], "\n"), Character: i - strings.LastIndex(src[:i], "\n") - 1}
	r := e.ResolverFor(uri, src)
	return r.ResolveVariableTypeTyped(name, r.Lines(src), pos, parser.ParseFile(src, token.Latest)).FullString()
}

const (
	typesCoreURI   = "file:///site/wp-includes/core.php"
	typesPluginURI = "file:///site/wp-content/plugins/shop/shop.php"
)

const typesCore = `<?php
class WP_Post {}
class WP_Query {
    public function get() {
        /** Fires before the query runs. */
        do_action_ref_array( 'pre_get_posts', array( &$this ) );
    }
}
class WC_Order {}
class WC_Refund {}
/**
 * Fires once a post has been saved.
 *
 * @param int     $post_id Post ID.
 * @param WP_Post $post    Post object.
 * @param mixed   $extra   Anything.
 */
do_action( 'save_post', $id, $anything, 1 );
/** This action is documented in wp-includes/core.php */
do_action( 'save_post', 2, make() );
do_action( 'own_types', new WC_Order(), 'text', $unknown );
/**
 * Without names.
 *
 * @param int Order ID.
 * @param \WC_Order Order object.
 */
do_action( 'nameless', 1, 2 );
do_action( 'two_places', new WC_Order(), new WC_Order() );
do_action( 'two_places', new WC_Refund(), $unknown );
do_action_ref_array( 'opaque', $args );
do_action( 'spread', new WC_Order(), ...$args );
do_action( 'shorter', new WC_Order() );
do_action( 'shorter', new WC_Order(), new WC_Refund() );
do_action_ref_array( 'keyed', array( new WC_Order(), 'k' => new WC_Order() ) );
add_action( 'never_fired', 'x' );
`

func TestHookClosureParameters(t *testing.T) {
	e, _ := hookEngine(map[string]string{typesCoreURI: typesCore})
	for code, want := range map[string]string{
		`add_action( 'save_post', function ( $id, $post ) { $id; $post; } );`:                        "WP_Post",
		`add_action( 'save_post', fn( $post ) => $post; );`:                                          "int",
		`\add_action( 'save_post', static function ( $a, $post ) { $post; }, 10, 2 );`:               "WP_Post",
		`add_filter( callback: function ( $a, $post ) { $post; }, hook_name: 'save_post' );`:         "WP_Post",
		`add_action( 'save_post', function ( $a, $b, $post ) { $post; } );`:                          "",
		`add_action( 'save_post', function ( $a, $b, $c, $post ) { $post; } );`:                      "",
		`add_action( 'save_post', function ( $a, WC_Order $post ) { $post; } );`:                     "WC_Order",
		`add_action( 'save_post', /** @param WC_Order $post */ function ( $a, $post ) { $post; } );`: "WC_Order",
		`add_action( 'pre_get_posts', function ( $post ) { $post; } );`:                              "WP_Query",
		`add_action( 'own_types', function ( $post ) { $post; } );`:                                  "WC_Order",
		`add_action( 'own_types', function ( $a, $post ) { $post; } );`:                              "string",
		`add_action( 'own_types', function ( $a, $b, $post ) { $post; } );`:                          "",
		`add_action( 'nameless', function ( $a, $post ) { $post; } );`:                               "WC_Order",
		`add_action( 'two_places', function ( $post ) { $post; } );`:                                 "WC_Order|WC_Refund",
		`add_action( 'two_places', function ( $a, $post ) { $post; } );`:                             "",
		`add_action( 'opaque', function ( $post ) { $post; } );`:                                     "",
		`add_action( 'keyed', function ( $post ) { $post; } );`:                                      "WC_Order",
		`add_action( 'keyed', function ( $a, $post ) { $post; } );`:                                  "",
		`add_action( 'spread', function ( $post ) { $post; } );`:                                     "WC_Order",
		`add_action( 'spread', function ( $a, $post ) { $post; } );`:                                 "",
		`add_action( 'shorter', function ( $a, $post ) { $post; } );`:                                "WC_Refund",
		`add_action( 'never_fired', function ( $post ) { $post; } );`:                                "",
		`add_action( "save_{$x}", function ( $a, $post ) { $post; } );`:                              "",
		`add_action( 'save_post', 'x', function ( $a, $post ) { $post; } );`:                         "",
		`remove_action( 'save_post', function ( $a, $post ) { $post; } );`:                           "",
		`other( 'save_post', function ( $a, $post ) { $post; } );`:                                   "",
		`$x->add_action( 'save_post', function ( $a, $post ) { $post; } );`:                          "",
	} {
		src := "<?php\nnamespace Shop;\nuse WC_Order;\n" + code + "\n"
		at := "$post; "
		if strings.Contains(code, "fn(") {
			at = "$post; )"
		}
		if got := typeAt(t, e, typesPluginURI, src, at); got != want {
			t.Errorf("%s\n\t$post = %q, want %q", code, got, want)
		}
	}
}

const typesPlugin = `<?php
namespace Shop;
use WC_Order;
\add_action( 'save_post', 'global_save', 10, 2 );
add_action( 'save_post', 'Shop\named_save', 10, 2 );
add_action( 'save_post', __NAMESPACE__ . '\joined_save', 10, 2 );
add_action( 'save_post', $prefix . 'dynamic_save', 10, 2 );
add_action( 'save_post', 'Shop\Listener::static_string', 10, 2 );
function named_save( $id, $named ) { $named; }
function joined_save( $id, $joined ) { $joined; $joined = 1; $joined .'reassigned'; }
function dynamic_save( $id, $dynamic ) { $dynamic; }
/** @param WC_Order $documented */
function never_added( $id, $lonely, $documented ) { $lonely; }

abstract class Base {
    public function hooks() {
        add_action( 'save_post', array( $this, 'on_save' ), 10, 2 );
        add_action( 'save_post', [ self::class, 'on_self' ], 10, 2 );
        add_action( 'save_post', [ __CLASS__, 'on_magic' ], 10, 2 );
        add_action( 'save_post', [ $this, 'inherited' ], 10, 2 );
        add_action( 'save_post', [ $other, 'on_other' ], 10, 2 );
        add_action( 'save_post', [ $this ], 10, 2 );
        add_action( 'save_post', [ get(), 'on_other' ], 10, 2 );
        add_action( 'save_post', [ $this, $method ], 10, 2 );
        add_action( 'save_post', [ $this, 'typed' ], 10, 2 );
        add_action( 'save_post', [ $this, 'twice' ], 10, 2 );
        add_action( 'own_types', [ $this, 'twice' ], 10, 2 );
        add_action( 'save_post', [ $this, 'unsure' ], 10, 2 );
        add_action( 'never_fired', [ $this, 'unsure' ], 10, 2 );
    }
    public function on_save( $id, $saved ) { $saved; }
    public static function on_self( $id, $selfish ) { $selfish; }
    public static function on_magic( $id, $magic ) { $magic; }
    public function on_other( $id, $other_post ) { $other_post; }
    public function typed( $id, WC_Order $typed ) { $typed; }
    public function twice( $id, $twice ) { $twice; }
    public function unsure( $id, $unsure ) { $unsure; }
}
class Child extends Base {
    public function inherited( $id, $child ) { $child; }
}
class Unrelated {
    public function on_save( $id, $unrelated ) { $unrelated; }
}
`

func TestHookCallbackParameters(t *testing.T) {
	const globalURI = "file:///site/wp-content/plugins/shop/global.php"
	global := "<?php\nfunction global_save( $id, $global ) { $global; }\n"
	e, _ := hookEngine(map[string]string{typesCoreURI: typesCore, typesPluginURI: typesPlugin, globalURI: global})
	if got := typeAt(t, e, globalURI, global, "$global; "); got != "WP_Post" {
		t.Errorf("a function added in another file: $global = %q, want WP_Post", got)
	}
	for marker, want := range map[string]string{
		"$named; ":                "WP_Post",
		"$joined; ":               "WP_Post",
		"$joined .'reassigned'; ": "int",
		"$dynamic; ":              "",
		"$lonely; ":               "",
		"$saved; ":                "WP_Post",
		"$selfish; ":              "WP_Post",
		"$magic; ":                "WP_Post",
		"$child; ":                "WP_Post",
		"$other_post; ":           "",
		"$typed; ":                "WC_Order",
		"$twice; ":                "string|WP_Post",
		"$unsure; ":               "",
		"$unrelated; ":            "",
	} {
		if got := typeAt(t, e, typesPluginURI, typesPlugin, marker); got != want {
			t.Errorf("at %q: %q, want %q", marker, got, want)
		}
	}
}

// What a hook passes is worked out again once the index changes, and a file
// whose text isn't the one its hooks were read from is left out.
func TestHookTypesFollowTheIndex(t *testing.T) {
	const fires = "file:///site/wp-content/fires.php"
	e, types := hookEngine(map[string]string{fires: "<?php\nclass A {}\nclass B {}\ndo_action( 'x', new A() );\n"})
	src := "<?php\nadd_action( 'x', function ( $a ) { $a; } );\n"
	check := func(when, want string) {
		t.Helper()
		if got := typeAt(t, e, typesPluginURI, src, "$a; "); got != want {
			t.Errorf("%s: $a = %q, want %q", when, got, want)
		}
	}
	check("at first", "A")
	changed := "<?php\nclass A {}\nclass B {}\n\ndo_action( 'x', new B() );\n"
	types.Index.IndexFile(fires, changed)
	check("before its hooks are read again", "")
	types.Hooks.IndexFile(fires, changed, nil)
	types.Index.AnswersChanged()
	check("after", "B")
}

func TestHookTypesCacheIsBounded(t *testing.T) {
	_, types := hookEngine(map[string]string{typesCoreURI: typesCore})
	r := resolve.NewResolver(types.Index)
	for i := range maxHookTypes + 1 {
		types.argumentType(r, strings.Repeat("x", i+1), 0)
	}
	if n := len(types.cache); n != 1 {
		t.Errorf("the cache holds %d hooks after overflowing, want 1", n)
	}
	if got := types.argumentType(r, "save_post", -1); !got.IsEmpty() {
		t.Errorf("argument -1 = %v", got)
	}
}
