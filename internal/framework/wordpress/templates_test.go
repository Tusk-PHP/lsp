package wordpress

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

const renderingPHP = `<?php
class WC_Order { public function get_total() {} }
class Email {
	/** @var object|bool */
	public $object;
	public function __construct() { $this->template_html = 'emails/done.php'; }
	public function trigger(WC_Order $order) { $this->object = $order; }
	public function content() {
		return wc_get_template_html($this->template_html, array('order' => $this->object, 'plain' => false, 'email' => $this));
	}
}
function account() {
	wc_get_template('myaccount/orders.php', array('has_orders' => 0 < count([]), 'count' => 3));
	wc_get_template('myaccount/orders.php', array('count' => 'many'));
	get_template_part('template-parts/content', 'page', array('title' => 'x'));
	load_template(__DIR__ . '/../templates/loaded.php', false, ['n' => 1]);
	wc_get_template('myaccount/opaque.php', $data);
	wc_get_template('myaccount/mixed.php', array('order' => 1));
	wc_get_template('myaccount/mixed.php', $data);
	wc_get_template($name, array('lost' => 1));
}
`

// templateProject writes a plugin that renders templates and returns its
// folder, the rendering file's URI, and the index and template data over it.
func templateProject(t *testing.T) (string, string, *symbols.Index, *TemplateData) {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"plugin/includes/render.php":            renderingPHP,
		"plugin/templates/emails/done.php":      "<?php\necho $order;\n",
		"plugin/templates/myaccount/orders.php": "<?php\necho $count;\n",
		"theme/template-parts/content-page.php": "<?php\necho $args;\n",
		"plugin/templates/loaded.php":           "<?php\necho $args;\n",
	}
	idx := symbols.NewIndex()
	data := NewTemplateData()
	for rel, src := range files {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		idx.IndexFile(symbols.PathToURI(path), src)
		data.IndexFile(symbols.PathToURI(path), src)
	}
	return root, symbols.PathToURI(filepath.Join(root, "plugin/includes/render.php")), idx, data
}

func TestTemplateVariablesAreTypedFromTheirRenders(t *testing.T) {
	root, _, idx, data := templateProject(t)
	types := &TemplateTypes{Data: data, Index: idx}
	e := resolve.NewEngine(idx)
	e.TemplateVar = types.VarType
	typeOf := func(rel, name string) string {
		t.Helper()
		uri := symbols.PathToURI(filepath.Join(root, rel))
		src := "<?php\necho " + name + ";\n"
		file := parser.ParseFile(src, token.Latest)
		r := e.ResolverFor(uri, src)
		return fullString(r.ResolveVariableTypeTyped(name, r.Lines(src), textpos.Position{Line: 1, Character: 6}, file))
	}
	cases := []struct{ template, name, want string }{
		{"plugin/templates/emails/done.php", "$order", "WC_Order"},
		{"plugin/templates/emails/done.php", "$plain", "bool"},
		{"plugin/templates/emails/done.php", "$email", "Email"},
		{"plugin/templates/emails/done.php", "$missing", ""},
		{"plugin/templates/myaccount/orders.php", "$has_orders", "bool"},
		{"plugin/templates/myaccount/orders.php", "$count", "int|string"},
		{"plugin/templates/myaccount/orders.php", "$args", "array{count: int|string, has_orders?: bool}"},
		{"theme/template-parts/content-page.php", "$args", "array{title: string}"},
		{"theme/template-parts/content-page.php", "$title", ""},
		{"plugin/templates/loaded.php", "$args", "array{n: int}"},
		{"plugin/templates/myaccount/opaque.php", "$args", ""},
		{"plugin/templates/myaccount/mixed.php", "$args", ""},
		{"plugin/includes/render.php", "$count", ""},
	}
	for _, tc := range cases {
		if got := typeOf(tc.template, tc.name); got != tc.want {
			t.Errorf("%s %s = %q, want %q", tc.template, tc.name, got, tc.want)
		}
	}
	// Asked again, the answer comes from the cache.
	if got := typeOf("plugin/templates/myaccount/orders.php", "$count"); got != "int|string" {
		t.Errorf("cached $count = %q", got)
	}
}

// fullString is FullString with each shape field's whole type.
func fullString(rt resolve.ResolvedType) string {
	if len(rt.Fields) == 0 {
		return rt.FullString()
	}
	parts := make([]string, len(rt.Fields))
	for i, f := range rt.Fields {
		opt := ""
		if f.Optional {
			opt = "?"
		}
		parts[i] = f.Key + opt + ": " + f.Type.FullString()
	}
	return rt.FQN + "{" + strings.Join(parts, ", ") + "}"
}

func TestTemplateDataFollowsFileChanges(t *testing.T) {
	root, renderURI, _, data := templateProject(t)
	orders := symbols.PathToURI(filepath.Join(root, "plugin/templates/myaccount/orders.php"))
	if got := len(data.rendersOf(orders)); got != 2 {
		t.Fatalf("orders.php has %d renders, want 2", got)
	}
	gen := data.Generation()
	data.IndexFile(renderURI, renderingPHP)
	if data.Generation() != gen {
		t.Error("indexing the same text again counted as a change")
	}
	data.IndexFile(renderURI, "<?php\nwc_get_template('myaccount/orders.php', array('count' => 1));\n")
	if got := len(data.rendersOf(orders)); got != 1 || data.Generation() == gen {
		t.Errorf("after an edit orders.php has %d renders, want 1", got)
	}
	data.IndexFile(renderURI, "")
	if got := len(data.rendersOf(orders)); got != 0 {
		t.Errorf("after removing the file orders.php has %d renders", got)
	}
	if len(data.files) != 0 || len(data.byName) != 0 {
		t.Errorf("leftovers: %d files, %d names", len(data.files), len(data.byName))
	}
	var none *TemplateData
	none.IndexFile(renderURI, renderingPHP)
	if none.Generation() != 0 {
		t.Error("a nil index has a generation")
	}
	if (*TemplateTypes)(nil).VarType(nil, orders, "$count").FullString() != "" {
		t.Error("nil TemplateTypes typed a variable")
	}
}

func TestTemplateRenderNames(t *testing.T) {
	uri := symbols.PathToURI("/site/wp-content/themes/t/functions.php")
	src := `<?php
get_template_part('parts/card', $kind, array('a' => 1));
get_template_part('/parts/hero', null, array('a' => 1));
load_template('/abs/path/x.php', true, array('a' => 1));
load_template(dirname(__FILE__) . '/x.php', true, array('a' => 1));
load_template(__DIR__ . 'x.php', true, array('a' => 1));
wc_get_template('a.php', array(...$more));
wc_get_template('b.php', array('a' => 1, 2 => 'x'));
wc_get_template('c.php');
wc_get_template(template_name: 'd.php', args: array('a' => 1));
`
	got := map[string]bool{}
	opaque := map[string]bool{}
	for _, r := range parseTemplateRenders(uri, src) {
		for _, n := range r.names {
			got[n] = true
			opaque[n] = r.opaque
		}
	}
	for _, want := range []string{"parts/card.php", "parts/hero.php", "/abs/path/x.php", "a.php", "b.php"} {
		if !got[want] {
			t.Errorf("no render of %s in %v", want, got)
		}
	}
	for _, unwanted := range []string{"parts/card-.php", "c.php", "d.php"} {
		if got[unwanted] {
			t.Errorf("a render of %s", unwanted)
		}
	}
	if len(got) != 5 || !opaque["a.php"] || !opaque["b.php"] {
		t.Errorf("renders %v, opaque %v", got, opaque)
	}
	for _, key := range []string{"order", "_x", "ü", "a1"} {
		if !isVarName(key) {
			t.Errorf("%q isn't a variable name", key)
		}
	}
	for _, key := range []string{"", "this", "1a", "a-b", "GLOBALS"} {
		if isVarName(key) {
			t.Errorf("%q is a variable name", key)
		}
	}
	if !mayRenderTemplates("get_template_part(") || mayRenderTemplates("<?php echo 1;") {
		t.Error("mayRenderTemplates")
	}
}
