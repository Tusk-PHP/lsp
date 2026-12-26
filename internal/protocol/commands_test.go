package protocol

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// declaredConstants returns the values of the package's constants of a type,
// by their names.
func declaredConstants(t *testing.T, typeName string) map[string]string {
	t.Helper()
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]string{}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		constantsIn(t, file, typeName, values)
	}
	return values
}

func constantsIn(t *testing.T, file *ast.File, typeName string, values map[string]string) {
	t.Helper()
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			constant := spec.(*ast.ValueSpec)
			if ident, ok := constant.Type.(*ast.Ident); !ok || ident.Name != typeName {
				continue
			}
			for i, name := range constant.Names {
				literal, ok := constant.Values[i].(*ast.BasicLit)
				if !ok {
					t.Fatalf("%s isn't declared with a string", name.Name)
				}
				value, err := strconv.Unquote(literal.Value)
				if err != nil {
					t.Fatal(err)
				}
				values[name.Name] = value
			}
		}
	}
}

// advertisedMismatches says how the values a list advertises differ from the
// constants declared: one missing, one that is no constant's, one repeated.
func advertisedMismatches[T ~string](declared map[string]string, advertised []T) []string {
	var problems []string
	for name, value := range declared {
		if !slices.Contains(advertised, T(value)) {
			problems = append(problems, name+" isn't advertised")
		}
	}
	values := slices.Collect(maps.Values(declared))
	for i, value := range advertised {
		if !slices.Contains(values, string(value)) {
			problems = append(problems, string(value)+" is advertised but not declared")
		}
		if slices.Contains(advertised[i+1:], value) {
			problems = append(problems, string(value)+" is advertised twice")
		}
	}
	slices.Sort(problems)
	return problems
}

func TestEveryCodeActionKindIsAdvertised(t *testing.T) {
	declared := declaredConstants(t, "CodeActionKind")
	if declared["CodeActionQuickFix"] != "quickfix" {
		t.Fatalf("the declared kinds aren't read: %v", declared)
	}
	for _, problem := range advertisedMismatches(declared, CodeActionKinds()) {
		t.Error(problem)
	}
}

func TestEveryCommandIsAdvertised(t *testing.T) {
	declared := declaredConstants(t, "CommandName")
	if declared["CommandCopyReference"] == "" {
		t.Fatalf("the declared commands aren't read: %v", declared)
	}
	for _, problem := range advertisedMismatches(declared, Commands()) {
		t.Error(problem)
	}
}

// A kind missing and another repeated leave as many advertised as declared.
func TestAdvertisedMismatchesDoNotCancelOut(t *testing.T) {
	declared := map[string]string{"A": "a", "B": "b"}
	for _, c := range []struct {
		advertised, want []string
	}{
		{[]string{"b", "a"}, nil},
		{[]string{"a", "a"}, []string{"B isn't advertised", "a is advertised twice"}},
		{[]string{"a", "c"}, []string{"B isn't advertised", "c is advertised but not declared"}},
	} {
		if got := advertisedMismatches(declared, c.advertised); !slices.Equal(got, c.want) {
			t.Errorf("%v: got %q, want %q", c.advertised, got, c.want)
		}
	}
}

func TestChangingAnAdvertisedListLeavesTheNextOneAlone(t *testing.T) {
	clear(CodeActionKinds())
	if slices.Contains(CodeActionKinds(), "") {
		t.Error("CodeActionKinds hands out a list it keeps")
	}
	clear(Commands())
	if slices.Contains(Commands(), "") {
		t.Error("Commands hands out a list it keeps")
	}
}

func TestCodeActionKindIn(t *testing.T) {
	tests := []struct {
		name string
		only []CodeActionKind
		kind CodeActionKind
		want bool
	}{
		{name: "empty only allows all", kind: CodeActionQuickFix, want: true},
		{name: "exact match", only: []CodeActionKind{CodeActionQuickFix}, kind: CodeActionQuickFix, want: true},
		{name: "parent kind matches child", only: []CodeActionKind{CodeActionSource}, kind: CodeActionSourceOrganizeImports, want: true},
		{name: "nested parent matches child", only: []CodeActionKind{CodeActionRefactor}, kind: CodeActionRefactorExtract, want: true},
		{name: "child does not match parent", only: []CodeActionKind{CodeActionRefactorExtract}, kind: CodeActionRefactor, want: false},
		{name: "different branch rejected", only: []CodeActionKind{CodeActionSource}, kind: CodeActionQuickFix, want: false},
		{name: "a prefix is not a parent", only: []CodeActionKind{"source.organize"}, kind: CodeActionSourceOrganizeImports, want: false},
	}
	for _, tt := range tests {
		if got := tt.kind.In(tt.only); got != tt.want {
			t.Errorf("%s: %q.In(%v) = %v, want %v", tt.name, tt.kind, tt.only, got, tt.want)
		}
	}
}
