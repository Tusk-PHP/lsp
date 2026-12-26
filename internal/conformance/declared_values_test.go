package conformance

import (
	"go/ast"
	"go/parser"
	gotoken "go/token"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/rule"
)

// goFiles parses the Go files under dir that aren't tests, by path.
func goFiles(t *testing.T, fset *gotoken.FileSet, dir string) map[string]*ast.File {
	t.Helper()
	files := map[string]*ast.File{}
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		files[path] = f
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// selected returns name when e is `pkg.name`, or "".
func selected(e ast.Expr, pkg string) string {
	if sel, ok := e.(*ast.SelectorExpr); ok {
		if x, ok := sel.X.(*ast.Ident); ok && x.Name == pkg {
			return sel.Sel.Name
		}
	}
	return ""
}

// field returns what a composite literal sets a field to, or nil.
func field(lit *ast.CompositeLit, name string) ast.Expr {
	for _, element := range lit.Elts {
		if kv, ok := element.(*ast.KeyValueExpr); ok {
			if key, ok := kv.Key.(*ast.Ident); ok && key.Name == name {
				return kv.Value
			}
		}
	}
	return nil
}

// codeActionKinds visits the kind of each protocol.CodeAction f makes or
// changes. kind is nil for one made without any; an empty one, returned when
// there is no action, isn't visited.
func codeActionKinds(f *ast.File, visit func(at ast.Node, kind ast.Expr)) {
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CompositeLit:
			if selected(n.Type, "protocol") == "CodeAction" && len(n.Elts) > 0 {
				visit(n, field(n, "Kind"))
			}
			// The type is left out of a list's elements.
			if list, ok := n.Type.(*ast.ArrayType); ok && selected(list.Elt, "protocol") == "CodeAction" {
				for _, element := range n.Elts {
					if lit, ok := element.(*ast.CompositeLit); ok && lit.Type == nil {
						visit(lit, field(lit, "Kind"))
					}
				}
			}
		case *ast.AssignStmt:
			for i, target := range n.Lhs {
				if sel, ok := target.(*ast.SelectorExpr); ok && sel.Sel.Name == "Kind" && i < len(n.Rhs) {
					if lit, ok := n.Rhs[i].(*ast.BasicLit); ok && lit.Kind == gotoken.STRING {
						visit(n, lit)
					}
				}
			}
		}
		return true
	})
}

// A code action's kind has to be one the server advertises. protocol's own
// tests check that every CodeActionKind constant is, so here each has to be
// one of those: `Kind: "refactor.rewrite"` compiles too.
func TestCodeActionsHaveADeclaredKind(t *testing.T) {
	fset := gotoken.NewFileSet()
	found := 0
	for _, dir := range []string{"analyzer", "lsp", "session"} {
		for _, f := range goFiles(t, fset, filepath.Join("..", dir)) {
			codeActionKinds(f, func(at ast.Node, kind ast.Expr) {
				found++
				if !strings.HasPrefix(selected(kind, "protocol"), "CodeAction") {
					t.Errorf("%s: a code action's kind isn't one of protocol's CodeActionKind constants", fset.Position(at.Pos()))
				}
			})
		}
	}
	if found < 10 {
		t.Errorf("only %d code actions were found", found)
	}
}

func TestCodeActionKindsAreFoundHoweverTheyAreWritten(t *testing.T) {
	f, err := parser.ParseFile(gotoken.NewFileSet(), "a.go", `package a
var one = protocol.CodeAction{Kind: protocol.CodeActionSource}
var two = &protocol.CodeAction{Kind: "refactor.rewrite"}
var three = []protocol.CodeAction{{Kind: "x"}, {Title: "no kind"}}
var other = protocol.CompletionItem{Kind: 1}
var empty = protocol.CodeAction{}
func f() { action.Kind = "y"; item.Kind = protocol.CompletionItemKindFile }
`, 0)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	codeActionKinds(f, func(_ ast.Node, kind ast.Expr) {
		switch kind := kind.(type) {
		case nil:
			got = append(got, "none")
		case *ast.BasicLit:
			got = append(got, kind.Value)
		default:
			got = append(got, selected(kind, "protocol"))
		}
	})
	if want := []string{"CodeActionSource", `"refactor.rewrite"`, `"x"`, "none", `"y"`}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// severities are the ones a rule's findings are made with, by rule.
type severities map[string]map[string]bool

func (s severities) add(code, severity string) {
	if s[code] == nil {
		s[code] = map[string]bool{}
	}
	s[code][severity] = true
}

// readSeverities reads the findings the functions of a package make. A code
// that isn't written in the finding is a variable the function sets, or a
// parameter its callers in the package pass.
func readSeverities(files []*ast.File, codes map[string]string, into severities) {
	calls := map[string][]*ast.CallExpr{} // function → the calls to it
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				switch fun := call.Fun.(type) {
				case *ast.Ident:
					calls[fun.Name] = append(calls[fun.Name], call)
				case *ast.SelectorExpr:
					calls[fun.Sel.Name] = append(calls[fun.Sel.Name], call)
				}
			}
			return true
		})
	}
	// codesOf returns the codes expressions name.
	codesOf := func(values []ast.Expr) []string {
		var out []string
		for _, value := range values {
			if code, ok := codes[selected(value, "rule")]; ok {
				out = append(out, code)
			}
		}
		return out
	}
	for _, f := range files {
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			finding := func(severity string, code ast.Expr) {
				found := codesOf([]ast.Expr{code})
				if name, ok := code.(*ast.Ident); ok {
					ast.Inspect(fn.Body, func(n ast.Node) bool {
						if set, ok := n.(*ast.AssignStmt); ok && len(set.Lhs) == 1 {
							if target, ok := set.Lhs[0].(*ast.Ident); ok && target.Name == name.Name {
								found = append(found, codesOf(set.Rhs)...)
							}
						}
						return true
					})
					for _, call := range calls[fn.Name.Name] {
						found = append(found, codesOf(call.Args)...)
					}
				}
				for _, code := range found {
					into.add(code, severity)
				}
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.CompositeLit:
					if severity, ok := strings.CutPrefix(selected(field(n, "Severity"), "rule"), "Severity"); ok {
						finding(severity, field(n, "Code"))
					}
				case *ast.AssignStmt: // f.Severity, f.Code = rule.SeverityWarning, code
					var severity string
					var code ast.Expr
					for i, target := range n.Lhs {
						if sel, ok := target.(*ast.SelectorExpr); ok && len(n.Lhs) == len(n.Rhs) {
							switch sel.Sel.Name {
							case "Severity":
								severity = strings.TrimPrefix(selected(n.Rhs[i], "rule"), "Severity")
							case "Code":
								code = n.Rhs[i]
							}
						}
					}
					if severity != "" && code != nil {
						finding(severity, code)
					}
				}
				return true
			})
		}
	}
}

// ruleConstants are the codes in rule.All by the name of their constant.
func ruleConstants(t *testing.T) map[string]string {
	t.Helper()
	codes := map[string]string{}
	for _, f := range goFiles(t, gotoken.NewFileSet(), filepath.Join("..", "rule")) {
		ast.Inspect(f, func(n ast.Node) bool {
			if spec, ok := n.(*ast.ValueSpec); ok && len(spec.Values) == 1 {
				if lit, ok := spec.Values[0].(*ast.BasicLit); ok {
					if code := rule.Code(strings.Trim(lit.Value, `"`)); slices.Contains(rule.All, code) {
						codes[spec.Names[0].Name] = string(code)
					}
				}
			}
			return true
		})
	}
	if len(codes) != len(rule.All) {
		t.Fatalf("read %d rule constants, want %d", len(codes), len(rule.All))
	}
	return codes
}

var (
	checkHeading    = regexp.MustCompile("^### `[a-z-]+`")
	checkCode       = regexp.MustCompile("`([a-z-]+)`")
	checkSeverities = regexp.MustCompile(`\*(Error|Warning|Info|Hint)\b[^*]*\*`)
)

// documentedCheck is an entry of docs/checks.md, which several codes may share.
type documentedCheck struct {
	codes      []string
	severities []string
}

func documentedChecks(page string) []documentedCheck {
	var checks []documentedCheck
	inEntry, inCode := false, false
	for line := range strings.Lines(page) {
		switch {
		case strings.HasPrefix(line, "```"):
			inCode = !inCode
		case inCode:
		case strings.HasPrefix(line, "#"):
			if inEntry = checkHeading.MatchString(line); inEntry {
				var check documentedCheck
				for _, m := range checkCode.FindAllStringSubmatch(line, -1) {
					check.codes = append(check.codes, m[1])
				}
				checks = append(checks, check)
			}
		case inEntry:
			for _, m := range checkSeverities.FindAllStringSubmatch(line, -1) {
				last := &checks[len(checks)-1]
				last.severities = append(last.severities, m[1])
			}
		}
	}
	return checks
}

// The severities a check's entry gives are the ones its findings are made with.
func TestChecksPageGivesTheRulesSeverities(t *testing.T) {
	used := severities{}
	codes, fset := ruleConstants(t), gotoken.NewFileSet()
	for _, dir := range []string{"checks", "framework"} {
		packages := map[string][]*ast.File{}
		for path, f := range goFiles(t, fset, filepath.Join("..", dir)) {
			packages[filepath.Dir(path)] = append(packages[filepath.Dir(path)], f)
		}
		for _, files := range packages {
			readSeverities(files, codes, used)
		}
	}
	page, err := os.ReadFile(filepath.Join("..", "..", "docs", "checks.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, check := range documentedChecks(string(page)) {
		want := map[string]bool{}
		for _, code := range check.codes {
			if len(used[code]) == 0 {
				t.Errorf("no finding of %s was found in the code", code)
			}
			maps.Copy(want, used[code])
		}
		documented := slices.Compact(slices.Sorted(slices.Values(check.severities)))
		if made := slices.Sorted(maps.Keys(want)); !slices.Equal(documented, made) {
			t.Errorf("docs/checks.md gives %v the severity %v, and their findings have %v", check.codes, documented, made)
		}
	}
}

func TestSeveritiesAreReadHoweverAFindingIsMade(t *testing.T) {
	f, err := parser.ParseFile(gotoken.NewFileSet(), "a.go", `package a
func direct() { use(Finding{Severity: rule.SeverityError, Code: rule.One}) }
func set(b bool) Finding { code := rule.One; if b { code = rule.Two }; return Finding{Code: code, Severity: rule.SeverityHint} }
func passed(code rule.Code) { f.Severity, f.Code = rule.SeverityInfo, code }
func caller() { passed(rule.Three); x.passed(rule.Two); other(rule.One) }
func external() { use(Finding{Severity: rule.SeverityWarning, Code: "x"}) }
`, 0)
	if err != nil {
		t.Fatal(err)
	}
	got := severities{}
	readSeverities([]*ast.File{f}, map[string]string{"One": "one", "Two": "two", "Three": "three"}, got)
	for code, want := range map[string][]string{"one": {"Error", "Hint"}, "two": {"Hint", "Info"}, "three": {"Info"}} {
		if made := slices.Sorted(maps.Keys(got[code])); !slices.Equal(made, want) {
			t.Errorf("%s: got %v, want %v", code, made, want)
		}
	}
}

func TestDocumentedSeveritiesAreRead(t *testing.T) {
	const page = "*Error.*\n### `one`\nText. *Info, on save.*\n```php\n# *Hint.*\n```\n### `two`, `three`\nA (*Info*), or b (*Hint*).\n*Warnings* aren't.\n## Group\n*Error.*\n"
	for _, text := range []string{page, strings.ReplaceAll(page, "\n", "\r\n")} {
		checks := documentedChecks(text)
		if len(checks) != 2 || !slices.Equal(checks[0].severities, []string{"Info"}) || !slices.Equal(checks[1].codes, []string{"two", "three"}) || !slices.Equal(checks[1].severities, []string{"Info", "Hint"}) {
			t.Errorf("got %+v", checks)
		}
	}
}
