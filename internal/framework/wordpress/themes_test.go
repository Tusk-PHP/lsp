package wordpress

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	phpparser "github.com/Tusk-PHP/parser/parser"
	"github.com/Tusk-PHP/parser/token"
)

// themeSite writes files, whose names are relative to a new folder, and
// returns the folder with its themes read.
func themeSite(t *testing.T, files map[string]string) (string, *Themes) {
	t.Helper()
	root := t.TempDir()
	for name, text := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	themes := NewThemes(root)
	for name := range files {
		if strings.HasSuffix(name, ".php") {
			themes.AddFile(symbols.PathToURI(filepath.Join(root, filepath.FromSlash(name))))
		}
	}
	return root, themes
}

const (
	parentStyle = "/*\nTheme Name: Shop\n*/\n"
	childStyle  = "/*\nTheme Name: Shop Child\nTemplate: shop\n*/\n"
)

// shopSite has a theme, its child, another theme, and a folder of a plugin's
// that isn't a theme.
var shopSite = map[string]string{
	"wp-content/themes/shop/style.css":                             parentStyle,
	"wp-content/themes/shop/functions.php":                         "",
	"wp-content/themes/shop/index.php":                             "",
	"wp-content/themes/shop/template-parts/content.php":            "",
	"wp-content/themes/shop/template-parts/content-page.php":       "",
	"wp-content/themes/shop/template-parts/content-none.php":       "",
	"wp-content/themes/shop/template-parts/entry-header.php":       "",
	"wp-content/themes/shop/template-parts/nav-main.php":           "",
	"wp-content/themes/shop/template-parts/nav-foot.php":           "",
	"wp-content/themes/shop-child/style.css":                       childStyle,
	"wp-content/themes/shop-child/index.php":                       "",
	"wp-content/themes/shop-child/template-parts/content-page.php": "",
	"wp-content/themes/shop-child/template-parts/content-sale.php": "",
	"wp-content/themes/blog/style.css":                             "/*\nTheme Name: Blog\n*/\n",
	"wp-content/themes/blog/blog.php":                              "",
	"wp-content/plugins/cart/cart.php":                             "",
	"wp-content/plugins/cart/themes/plain/plain.php":               "",
}

const (
	inShop  = "wp-content/themes/shop/index.php"
	inChild = "wp-content/themes/shop-child/index.php"
	inBlog  = "wp-content/themes/blog/blog.php"
	inCart  = "wp-content/plugins/cart/cart.php"
)

// templateArgAt reads the template named at `|` in code.
func templateArgAt(t *testing.T, themes *Themes, code string) (TemplateArg, bool) {
	t.Helper()
	at := strings.Index(code, "|")
	src := "<?php\n" + code[:at] + code[at+1:]
	arg, _ := ast.CallArgAt(phpparser.Parse(src, token.Latest), src, uint32(at+len("<?php\n")))
	return themes.TemplateArg(arg)
}

func TestThemesFindTheTemplateWordPressLoads(t *testing.T) {
	root, themes := themeSite(t, shopSite)
	for _, c := range []struct{ from, code, want string }{
		{inChild, `get_template_part('template-parts/con|tent', 'page');`, "shop-child/template-parts/content-page.php"},
		{inChild, `get_template_part('template-parts/content', 'pa|ge');`, "shop-child/template-parts/content-page.php"},
		{inChild, `get_template_part('template-parts/content', 'no|ne');`, "shop/template-parts/content-none.php"},
		{inChild, `get_template_part('template-parts/content', 'zz|z');`, "shop/template-parts/content.php"},
		{inChild, `get_template_part('template-parts/con|tent');`, "shop/template-parts/content.php"},
		{inChild, `get_template_part('template-parts/con|tent', '');`, "shop/template-parts/content.php"},
		{inChild, `get_template_part('template-parts/con|tent', $type);`, "shop/template-parts/content.php"},
		{inChild, `get_template_part('/template-parts/con|tent');`, "shop/template-parts/content.php"},
		{inChild, `get_template_part(name: 'page', slug: 'template-parts/con|tent');`, "shop-child/template-parts/content-page.php"},
		{inChild, `GET_TEMPLATE_PART('template-parts/con|tent');`, "shop/template-parts/content.php"},
		{inChild, `get_template_part('template-parts/na|v');`, ""},
		{inChild, `get_template_part("template-parts/{$a}con|tent");`, ""},
		{inChild, `get_template_part($slug, 'pa|ge');`, ""},
		{inChild, `get_template_part('template-parts/content', null, 'pa|ge');`, ""},
		{inChild, `get_header('pa|ge');`, ""},
		{inChild, `get_template_part(['template-parts/con|tent']);`, ""},
		{inChild, `locate_template('template-parts/con|tent.php');`, "shop/template-parts/content.php"},
		{inChild, `locate_template(['nope.php', 'template-parts/content-pa|ge.php']);`, "shop-child/template-parts/content-page.php"},
		{inChild, `locate_template(['no|pe.php', 'template-parts/content.php']);`, ""},
		{inChild, `locate_template('template-parts/con|tent');`, ""},
		{inChild, `locate_template('x.php', 'template-parts/con|tent.php');`, ""},
		// The parent's only child is the theme that runs it.
		{inShop, `get_template_part('template-parts/con|tent', 'page');`, "shop-child/template-parts/content-page.php"},
		{inBlog, `get_template_part('template-parts/con|tent');`, ""},
		// A plugin's templates come from whichever theme has them.
		{inCart, `locate_template('template-parts/content-pa|ge.php');`, "shop-child/template-parts/content-page.php"},
		{inCart, `locate_template('blo|g.php');`, "blog/blog.php"},
		{inCart, `locate_template('pla|in.php');`, ""},
	} {
		got := ""
		if arg, ok := templateArgAt(t, themes, c.code); ok {
			if uri, ok := themes.Find(symbols.PathToURI(filepath.Join(root, c.from)), arg); ok {
				path, err := symbols.URIToPath(uri)
				if err != nil {
					t.Fatal(err)
				}
				rel, _ := filepath.Rel(filepath.Join(root, "wp-content", "themes"), path)
				got = filepath.ToSlash(rel)
			}
		}
		if got != c.want {
			t.Errorf("%s in %s: got %q, want %q", c.code, c.from, got, c.want)
		}
	}
}

func templateNamesOf(templates []Template) string {
	var out []string
	for _, tpl := range templates {
		out = append(out, tpl.Name+"="+tpl.File)
	}
	return strings.Join(out, " ")
}

func TestThemesOfferTheTemplatesOfTheThemeAndItsParent(t *testing.T) {
	root, themes := themeSite(t, shopSite)
	for _, c := range []struct{ from, code, want string }{
		{inChild, `get_template_part('template-parts/c|');`, "template-parts/content=template-parts/content.php" +
			" template-parts/content-none=template-parts/content-none.php template-parts/content-page=template-parts/content-page.php template-parts/content-sale=template-parts/content-sale.php"},
		// nav.php isn't there, but two files are named after it.
		{inChild, `get_template_part('template-parts/n|');`, "template-parts/nav=template-parts/nav-*.php" +
			" template-parts/nav-foot=template-parts/nav-foot.php template-parts/nav-main=template-parts/nav-main.php"},
		{inChild, `get_template_part('template-parts/e|');`, "template-parts/entry-header=template-parts/entry-header.php"},
		{inBlog, `get_template_part('|');`, "blog=blog.php"},
		{inShop, `get_template_part('fun|');`, ""},
		{inChild, `get_template_part('template-parts/content', '|');`, "none=template-parts/content-none.php page=template-parts/content-page.php sale=template-parts/content-sale.php"},
		{inChild, `get_template_part('template-parts/content', 'p|a');`, "page=template-parts/content-page.php"},
		{inChild, `get_template_part('template', '|');`, ""},
		{inChild, `get_template_part($slug, '|');`, ""},
		{inChild, `locate_template('template-parts/content-|');`, "template-parts/content-none.php=template-parts/content-none.php template-parts/content-page.php=template-parts/content-page.php template-parts/content-sale.php=template-parts/content-sale.php"},
		{inBlog, `locate_template(['|']);`, "blog.php=blog.php"},
		{inCart, `locate_template('b|');`, "blog.php=blog.php"},
		{inCart, `locate_template('p|');`, ""},
	} {
		arg, _ := templateArgAt(t, themes, c.code)
		if got := templateNamesOf(themes.Matching(symbols.PathToURI(filepath.Join(root, c.from)), arg)); got != c.want {
			t.Errorf("%s in %s: got\n%q, want\n%q", c.code, c.from, got, c.want)
		}
	}
}

// Which of several children runs a theme can't be told, so the theme's own
// file is found.
func TestThemesWithSeveralChildrenUseTheirOwnFiles(t *testing.T) {
	root, themes := themeSite(t, map[string]string{
		"wp-content/themes/shop/style.css": parentStyle,
		"wp-content/themes/shop/a.php":     "",
		"wp-content/themes/one/style.css":  childStyle,
		"wp-content/themes/one/a.php":      "",
		"wp-content/themes/two/style.css":  childStyle,
		"wp-content/themes/two/a.php":      "",
	})
	arg, _ := templateArgAt(t, themes, `get_template_part('|a');`)
	want := symbols.PathToURI(filepath.Join(root, "wp-content/themes/shop/a.php"))
	if got, _ := themes.Find(want, arg); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A site with two themes folders, as a network of them checked out together,
// keeps their themes apart.
func TestThemesOfAnotherFolderAreNotFamily(t *testing.T) {
	root, themes := themeSite(t, map[string]string{
		"one/themes/child/style.css": childStyle,
		"one/themes/child/b.php":     "",
		"two/themes/shop/style.css":  parentStyle,
		"two/themes/shop/a.php":      "",
	})
	themes.AddFile("file:///elsewhere/themes/shop/a.php")
	arg, _ := templateArgAt(t, themes, `get_template_part('a|');`)
	if arg.Partial() != "a" {
		t.Errorf("partial = %q", arg.Partial())
	}
	if got, ok := themes.Find(symbols.PathToURI(filepath.Join(root, "one/themes/child/b.php")), arg); ok {
		t.Errorf("got %q", got)
	}
}

func TestThemeOpenedOnItsOwn(t *testing.T) {
	root, themes := themeSite(t, map[string]string{
		"style.css":            parentStyle,
		"index.php":            "",
		"parts/themes/a/b.php": "",
	})
	from := symbols.PathToURI(filepath.Join(root, "index.php"))
	arg, _ := templateArgAt(t, themes, `get_template_part('parts/themes/a/|b');`)
	if got, _ := themes.Find(from, arg); got != symbols.PathToURI(filepath.Join(root, "parts/themes/a/b.php")) {
		t.Errorf("got %q", got)
	}
}

func TestThemesForgetARemovedFile(t *testing.T) {
	root, themes := themeSite(t, shopSite)
	from := symbols.PathToURI(filepath.Join(root, inBlog))
	arg, _ := templateArgAt(t, themes, `get_template_part('|blog');`)
	if _, ok := themes.Find(from, arg); !ok {
		t.Fatal("the template isn't found")
	}
	themes.RemoveFile(from)
	themes.RemoveFile(from)
	if got, ok := themes.Find(from, arg); ok {
		t.Errorf("a removed file is found: %s", got)
	}
	themes.AddFile("untitled:x.php")
	if got := themes.Matching("untitled:x.php", arg); len(got) == 0 {
		t.Error("a file outside the project gets no theme's templates")
	}
}

func TestNoThemes(t *testing.T) {
	var themes *Themes
	themes.AddFile("file:///a.php")
	themes.RemoveFile("file:///a.php")
	if _, ok := templateArgAt(t, themes, `get_template_part('|a');`); ok {
		t.Error("a project that isn't WordPress has template names")
	}
}
