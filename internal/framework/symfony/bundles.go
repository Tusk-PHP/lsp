package symfony

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/ast"
	phpparser "github.com/Tusk-PHP/lsp/internal/php/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// Bundle is a bundle config/bundles.php enables: its class and the
// environments it's enabled in. All is set for `'all' => true`; In lists the
// environments set to true, NotIn those set to false.
type Bundle struct {
	Class string
	All   bool
	In    []string
	NotIn []string
}

// Bundles reads the bundles the Symfony project at root enables, from
// config/bundles.php, in the order it lists them. A bundle enabled in no
// environment is left out; nil when the file can't be read.
func Bundles(root string, grammarOf func(uri string) phpparser.GrammarRange) []Bundle {
	path := filepath.Join(root, "config", "bundles.php")
	content, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	source := string(content)
	var bundles []Bundle
	for _, stmt := range parser.ParseTreeIn(source, grammarOf(symbols.PathToURI(path))).Stmts {
		ret, ok := stmt.(*ast.Return)
		if !ok {
			continue
		}
		list, ok := ret.Value.(*ast.Array)
		if !ok {
			return nil
		}
		for _, item := range list.Items {
			if item == nil || item.Key == nil {
				continue
			}
			class := classConstantName(item.Key, source)
			envs, ok := item.Value.(*ast.Array)
			if class == "" || !ok {
				continue
			}
			b := Bundle{Class: class}
			for _, env := range envs.Items {
				if env == nil || env.Key == nil {
					continue
				}
				name, ok := ast.StringValue(env.Key, source)
				if !ok {
					continue
				}
				switch on := boolValue(env.Value, source); {
				case on && name == "all":
					b.All = true
				case on:
					b.In = append(b.In, name)
				case name != "all":
					b.NotIn = append(b.NotIn, name)
				}
			}
			if b.All || len(b.In) > 0 {
				bundles = append(bundles, b)
			}
		}
		break
	}
	return bundles
}

// classConstantName is the class a `Foo\Bar::class` key names, fully
// qualified (bundles.php has no namespace), or a string key's class.
func classConstantName(expr ast.Expr, source string) string {
	if fetch, ok := expr.(*ast.ClassConstFetch); ok {
		name, ok := fetch.Name.(*ast.IdentifierExpr)
		class, isConst := fetch.Class.(*ast.ConstFetch)
		if !ok || !token.EqualFold(name.Text(source), "class") || !isConst || class.Name == nil {
			return ""
		}
		switch name := class.Name.Text(source); token.FoldName(name) {
		case "static", "self", "parent":
			return ""
		default:
			return strings.TrimPrefix(name, `\`)
		}
	}
	if s, ok := ast.StringValue(expr, source); ok {
		return strings.TrimPrefix(s, `\`)
	}
	return ""
}

func boolValue(expr ast.Expr, source string) bool {
	c, ok := expr.(*ast.ConstFetch)
	return ok && c.Name != nil && token.EqualFold(c.Name.Text(source), "true")
}

// BundleConfigDirs are where a bundle whose class is declared in classFile
// keeps its service configuration: Resources/config beside the class, and,
// for a bundle laid out as Symfony recommends since 5 (the class in src/),
// config/ beside src/.
func BundleConfigDirs(classFile string) []string {
	dir := filepath.Dir(classFile)
	dirs := []string{filepath.Join(dir, "Resources", "config")}
	if filepath.Base(dir) == "src" {
		dirs = append(dirs, filepath.Join(filepath.Dir(dir), "config"))
	}
	return dirs
}
