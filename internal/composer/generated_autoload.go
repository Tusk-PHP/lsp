package composer

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/php/ast"
	phpparser "github.com/Tusk-PHP/lsp/internal/php/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
)

func appendGeneratedClassAutoload(entries []AutoloadEntry, rootPath string) []AutoloadEntry {
	psr4 := readGeneratedNamespaces(rootPath, "autoload_psr4.php")
	entries = append(entries, parsePSR4(psr4, "", true)...)
	psr0 := readGeneratedNamespaces(rootPath, "autoload_namespaces.php")
	entries = append(entries, parsePSR0(psr0, "")...)
	return appendGeneratedFiles(entries, rootPath, "autoload_classmap.php")
}

func readGeneratedNamespaces(rootPath, name string) map[string]interface{} {
	items, src := readGeneratedArray(rootPath, name)
	if len(items) == 0 {
		return nil
	}
	vendorDir := filepath.Join(rootPath, "vendor")
	vendorPrefix := vendorDir + string(filepath.Separator)
	dirs := map[string]string{"$vendorDir": vendorDir, "$baseDir": rootPath}
	mappings := make(map[string]interface{}, len(items))
	for _, item := range items {
		if item == nil {
			continue
		}
		prefix, ok := ast.StringValue(item.Key, src)
		paths, isArray := item.Value.(*ast.Array)
		if !ok || !isArray {
			continue
		}
		var resolved []interface{}
		for _, path := range paths.Items {
			if path == nil {
				continue
			}
			if dir, ok := generatedAutoloadPath(path.Value, src, dirs); ok && (dir == vendorDir || strings.HasPrefix(dir, vendorPrefix)) {
				resolved = append(resolved, dir)
			}
		}
		mappings[prefix] = resolved
	}
	return mappings
}

func appendComposerAutoloadFiles(entries []AutoloadEntry, rootPath string) []AutoloadEntry {
	return appendGeneratedFiles(entries, rootPath, "autoload_files.php")
}

func appendGeneratedFiles(entries []AutoloadEntry, rootPath, name string) []AutoloadEntry {
	items, src := readGeneratedArray(rootPath, name)
	if len(items) == 0 {
		return entries
	}

	seen := make(map[string]bool, len(entries)+len(items))
	for _, entry := range entries {
		if entry.IsFile {
			seen[filepath.Clean(entry.Path)] = true
		}
	}

	vendorDir := filepath.Join(rootPath, "vendor")
	vendorPrefix := vendorDir + string(filepath.Separator)
	dirs := map[string]string{"$vendorDir": vendorDir, "$baseDir": rootPath}
	for _, item := range items {
		if item == nil {
			continue
		}
		path, ok := generatedAutoloadPath(item.Value, src, dirs)
		if !ok || seen[path] {
			continue
		}
		isVendor := strings.HasPrefix(path, vendorPrefix)
		if name == "autoload_classmap.php" {
			if !isVendor {
				continue
			}
		} else if !strings.HasSuffix(path, ".php") {
			continue
		}
		seen[path] = true
		entries = append(entries, AutoloadEntry{Path: path, IsVendor: isVendor, IsFile: true})
	}
	return entries
}

func readGeneratedArray(rootPath, name string) ([]*ast.ArrayItem, string) {
	data, err := os.ReadFile(filepath.Join(vendorComposerDir(rootPath), name))
	if err != nil {
		return nil, ""
	}
	src := string(data)
	if array := phpparser.Parse(src, token.Latest).ReturnedArray(); array != nil {
		return array.Items, src
	}
	return nil, ""
}

func generatedAutoloadPath(value ast.Expr, src string, dirs map[string]string) (string, bool) {
	concat, ok := value.(*ast.Binary)
	if !ok || concat.Op != token.Dot {
		return "", false
	}
	dir, ok := concat.Left.(*ast.Variable)
	if !ok {
		return "", false
	}
	base, ok := dirs[dir.Text(src)]
	if !ok {
		return "", false
	}
	rel, ok := ast.StringValue(concat.Right, src)
	if !ok {
		return "", false
	}
	return filepath.Join(base, rel), true
}
