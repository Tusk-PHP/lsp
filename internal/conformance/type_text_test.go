package conformance

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// A type is parsed once, by internal/types, and everyone reads its structure
// (types.Share, resolve.TypeOf). Reading it from its text again is how unions
// inside a shape or a callable used to be cut in half.
var typeTextReaders = []struct {
	pattern *regexp.Regexp
	in      string // the package that may
	instead string
}{
	{regexp.MustCompile(`\btypes\.ParseTypeExpr\(`), "types", "types.Share(text).Expr()"},
	{regexp.MustCompile(`\bresolve\.ParseGenericType\(`), "resolve", "resolve.TypeOf(types.Share(text))"},
	{regexp.MustCompile(`\bstrings\.(Split|SplitN|SplitSeq|Cut|Index|LastIndex|FieldsFunc)\([^\n]*"\|"\)`), "types", "TypeExpr.UnionMembers or ResolvedType.Parts"},
}

// notTypes are the files that split something else at a `|`.
var notTypes = map[string]string{
	"composer/php_constraint.go": "version constraints",
}

func TestTypesAreNotReadFromTheirTextAgain(t *testing.T) {
	root := ".."
	used := map[string]bool{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(src), "\n") {
			for _, r := range typeTextReaders {
				if !r.pattern.MatchString(line) || strings.HasPrefix(rel, r.in+"/") {
					continue
				}
				if notTypes[rel] != "" {
					used[rel] = true
					continue
				}
				t.Errorf("%s:%d reads a type from its text: use %s", rel, i+1, r.instead)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for file := range notTypes {
		if !used[file] {
			t.Errorf("%s no longer splits anything at a `|`: take it off the list", file)
		}
	}
}
