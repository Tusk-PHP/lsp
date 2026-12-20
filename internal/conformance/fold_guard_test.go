package conformance

import (
	"go/ast"
	"go/parser"
	gotoken "go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The packages that compare PHP names. In them, strings.ToLower and
// strings.EqualFold (which fold Unicode) are allowed only on a line marked
// "// not a PHP name"; PHP names go through the parser module's
// token.FoldName, token.FoldKey and token.EqualFold.
var foldGuardedPackages = []string{
	"internal/parser",
	"internal/types",
	"internal/symbols",
	"internal/scope",
	"internal/resolve",
	"internal/source",
	"internal/hover",
	"internal/inlayhint",
	"internal/completion",
	"internal/checks",
	"internal/analyzer",
}

const notAPHPName = "// not a PHP name"

func TestNamesFoldWithTheASCIIHelpersOnly(t *testing.T) {
	root := filepath.Join("..", "..")
	fset := gotoken.NewFileSet()
	for _, pkg := range foldGuardedPackages {
		dir, recursive := strings.CutSuffix(pkg, "/...")
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if !recursive && path != filepath.Join(root, dir) {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			checkFoldCalls(t, fset, path)
			return nil
		})
		if err != nil {
			t.Fatalf("walking %s: %v", pkg, err)
		}
	}
}

func checkFoldCalls(t *testing.T, fset *gotoken.FileSet, path string) {
	t.Helper()
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	f, err := parser.ParseFile(fset, path, src, 0)
	if err != nil {
		t.Fatalf("parsing %s: %v", path, err)
	}
	lines := strings.Split(string(src), "\n")
	ast.Inspect(f, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		pkg, ok := sel.X.(*ast.Ident)
		if !ok || pkg.Name != "strings" || (sel.Sel.Name != "ToLower" && sel.Sel.Name != "EqualFold") {
			return true
		}
		pos := fset.Position(sel.Pos())
		if strings.Contains(lines[pos.Line-1], notAPHPName) {
			return true
		}
		t.Errorf("%s: strings.%s folds Unicode case; PHP names fold ASCII only (token.FoldName, FoldKey, EqualFold), or mark the line %q", pos, sel.Sel.Name, notAPHPName)
		return true
	})
}
