package conformance

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// packageLayers is the layer table from AGENTS.md ("Architecture today"): a
// package may import only from its own layer or an earlier one. A package
// belongs to the longest entry that names it or one of its parents, so
// composer/cardhover sits in layer 5 while the rest of composer is in 4. A new
// package fails TestLayerOrder until it is given a layer here and in AGENTS.md.
var packageLayers = map[string]int{
	// 1. Wire types and identifiers.
	"textpos":  1,
	"protocol": 1,
	"rule":     1,
	"strict":   1,

	// 2. Language core.
	"php":       2,
	"parser":    2,
	"types":     2,
	"phparray":  2,
	"stubs":     2,
	"phpdetect": 2,
	"document":  2,

	// 3. Index and resolution.
	"symbols": 3,
	"scope":   3,
	"resolve": 3,
	"source":  3,

	// 4. Project context.
	"config":    4,
	"composer":  4,
	"coverage":  4,
	"framework": 4,
	"container": 4,
	"models":    4,
	"indexing":  4,
	"workspace": 4,

	// 5. Features.
	"completion":         5,
	"hover":              5,
	"analyzer":           5,
	"inlayhint":          5,
	"checks":             5,
	"diagnostics":        5,
	"symquery":           5,
	"introspect":         5,
	"deps":               5,
	"unuseddeps":         5,
	"graph":              5,
	"composer/cardhover": 5,
	"session":            5,

	// 6. Transports.
	"lsp":       6,
	"mcpserver": 6,

	// 7. Tests across everything.
	"conformance": 7,
}

// Imports that go against the layer order and are still allowed, as
// "importer -> imported". Keep it empty: move the shared piece down instead.
// The test fails when an entry here is no longer needed.
var layerOrderAllowlist = map[string]bool{}

// layerOf returns the layer of pkg (a path under internal/), or 0 when no
// entry covers it.
func layerOf(pkg string) int {
	for p := pkg; ; {
		if layer, ok := packageLayers[p]; ok {
			return layer
		}
		i := strings.LastIndexByte(p, '/')
		if i < 0 {
			return 0
		}
		p = p[:i]
	}
}

// TestLayerOrder fails when a package imports one from a later layer, in
// non-test files of any platform, or when a package has no layer.
func TestLayerOrder(t *testing.T) {
	internalDir := filepath.Join("..", "..", "internal")
	found := map[string]bool{}
	unlayered := map[string]bool{}
	fset := token.NewFileSet()

	err := filepath.WalkDir(internalDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(internalDir, filepath.Dir(path))
		if err != nil {
			return err
		}
		pkg := filepath.ToSlash(rel)
		from := layerOf(pkg)
		if from == 0 {
			unlayered[pkg] = true
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range f.Imports {
			ipath, err := strconv.Unquote(imp.Path.Value)
			if err != nil || !strings.HasPrefix(ipath, internalImportPrefix) {
				continue
			}
			target := strings.TrimPrefix(ipath, internalImportPrefix)
			if to := layerOf(target); to > from {
				found[pkg+" -> "+target] = true
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, pkg := range sortedKeys(unlayered) {
		t.Errorf("internal/%s has no layer: add it to packageLayers and to the layer list in AGENTS.md", pkg)
	}
	for _, edge := range sortedKeys(found) {
		if !layerOrderAllowlist[edge] {
			t.Errorf("import from a later layer: %s (move the shared piece down instead; see AGENTS.md, \"Architecture today\")", edge)
		}
	}
	for _, edge := range sortedKeys(layerOrderAllowlist) {
		if !found[edge] {
			t.Errorf("%s no longer happens: remove it from layerOrderAllowlist", edge)
		}
	}
}

func sortedKeys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
