package symfony

import (
	"path/filepath"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// twigPath is a folder twig.paths in config/packages/twig.yaml adds to the
// template loader, and the namespace it adds it under ("" for the main one).
type twigPath struct {
	dir       string
	namespace string
}

// twigConfigFile is where the app configures Twig.
func twigConfigFile(root string) string {
	return filepath.Join(root, "config", "packages", "twig.yaml")
}

// twigConfig is what config/packages/twig.yaml says that the templates need.
type twigConfig struct {
	paths   []twigPath
	globals []twigGlobal
}

// readTwigConfig reads the app's config/packages/twig.yaml.
func readTwigConfig(root string) twigConfig {
	path := twigConfigFile(root)
	source, err := textpos.ReadText(path)
	if err != nil {
		return twigConfig{}
	}
	return twigConfig{paths: parseTwigPaths(root, source), globals: parseTwigGlobals(symbols.PathToURI(path), source)}
}

// yamlLine is a line of a YAML file, without its comment.
type yamlLine struct {
	number, indent int
	text           string
}

// twigConfigEntry returns the lines nested below an entry of the top-level
// twig key, such as `paths`.
func twigConfigEntry(content, entry string) []yamlLine {
	var (
		lines     []yamlLine
		inTwig    bool
		twigChild = -1
		inEntry   bool
	)
	for number, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(stripYAMLComment(line))
		if trimmed == "" {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		if indent == 0 {
			inTwig, inEntry, twigChild = trimmed == "twig:", false, -1
			continue
		}
		if !inTwig {
			continue
		}
		if twigChild == -1 {
			twigChild = indent
		}
		if indent <= twigChild {
			inEntry = indent == twigChild && trimmed == entry+":"
			continue
		}
		if inEntry {
			lines = append(lines, yamlLine{number: number, indent: indent, text: trimmed})
		}
	}
	return lines
}

// parseTwigPaths reads the paths entry of the top-level twig key, written as
// a mapping from folder to namespace (~ for none) or as a list of folders.
// A folder is relative to the project, or starts with %kernel.project_dir%;
// one naming another parameter can't be found and is skipped.
func parseTwigPaths(root, content string) []twigPath {
	var paths []twigPath
	for _, line := range twigConfigEntry(content, "paths") {
		var dir, namespace string
		if item, ok := strings.CutPrefix(line.text, "- "); ok {
			dir = unquoteYAML(item)
		} else {
			key, value, ok := cutYAMLKey(line.text)
			if !ok {
				continue
			}
			dir, namespace = unquoteYAML(key), unquoteYAML(value)
			if namespace == "~" || namespace == "null" {
				namespace = ""
			}
		}
		if dir = twigPathDir(root, dir); dir != "" {
			paths = append(paths, twigPath{dir: dir, namespace: strings.TrimPrefix(namespace, "@")})
		}
	}
	return paths
}

// twigPathDir is the folder a twig.paths entry names, or "". Only a folder
// inside the project is read: the configuration comes with the project, and
// a folder outside it (/, ../..) would have the walk list the whole disk.
func twigPathDir(root, dir string) string {
	if rest, ok := strings.CutPrefix(dir, "%kernel.project_dir%"); ok {
		dir = strings.TrimPrefix(rest, "/")
	}
	if dir == "" || strings.Contains(dir, "%") {
		return ""
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(root, filepath.FromSlash(dir))
	}
	dir = filepath.Clean(dir)
	if !inside(root, dir) {
		return ""
	}
	// A link inside the project can still lead out of it: check where the
	// folder really is. The path as written is kept, as the editor names it.
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return ""
	}
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil || !inside(realRoot, realDir) {
		return ""
	}
	return dir
}

// inside reports whether path is dir or under it.
func inside(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// cutYAMLKey splits `key: value` at the colon that ends the key, which may
// be quoted and hold colons of its own.
func cutYAMLKey(s string) (key, value string, ok bool) {
	if q := s[0]; q == '\'' || q == '"' {
		end := strings.IndexByte(s[1:], q)
		if end < 0 {
			return "", "", false
		}
		rest := strings.TrimSpace(s[end+2:])
		if !strings.HasPrefix(rest, ":") {
			return "", "", false
		}
		return s[:end+2], strings.TrimSpace(rest[1:]), true
	}
	i := strings.Index(s, ": ")
	if i < 0 {
		if strings.HasSuffix(s, ":") {
			return s[:len(s)-1], "", true
		}
		return "", "", false
	}
	return s[:i], strings.TrimSpace(s[i+2:]), true
}

func unquoteYAML(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[0] == '\'' || s[0] == '"') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return s
}

// stripYAMLComment drops a comment: a # at the start or after a space,
// outside quotes.
func stripYAMLComment(line string) string {
	var quote byte
	for i := 0; i < len(line); i++ {
		switch c := line[i]; {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case c == '#' && (i == 0 || line[i-1] == ' ' || line[i-1] == '\t'):
			return line[:i]
		}
	}
	return line
}
