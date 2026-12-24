// Package livewire is what the server knows about Livewire: where an app's
// components and their views are, which view belongs to which component, and
// the members Livewire gives a component.
package livewire

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/composer"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/ast"
	phpparser "github.com/Tusk-PHP/parser/parser"
	"github.com/Tusk-PHP/parser/token"
)

// Config is what an app's config/livewire.php says, with Livewire's defaults
// for what it leaves out.
type Config struct {
	// ClassNamespace is where class components live (`class_namespace`).
	ClassNamespace string
	// ViewPath is the directory of their views (`view_path`).
	ViewPath string
	// Locations are the directories Livewire 4 registers for views and
	// single-file and multi-file components (`component_locations`).
	// LocationsKnown is false when an entry can't be read, so a component
	// may live anywhere.
	Locations      []string
	LocationsKnown bool
	// Namespaces are the directories of the view components written with a
	// prefix, `<livewire:pages::settings>`, by that prefix
	// (`component_namespaces`). An entry that can't be read is left out.
	Namespaces map[string]string
}

// ReadConfig reads the Livewire config of the app at root: what its own
// config/livewire.php leaves out is as in the installed Livewire's.
func ReadConfig(root string) Config {
	c := Config{
		ClassNamespace: `App\Livewire`,
		ViewPath:       filepath.Join(root, "resources", "views", "livewire"),
		LocationsKnown: true,
	}
	vendor := filepath.Join(composer.VendorDir(root), "livewire", "livewire")
	installed := isDir(vendor)
	if installed {
		c.read(root, filepath.Join(vendor, "config", "livewire.php"), installed)
	}
	c.read(root, filepath.Join(root, "config", "livewire.php"), installed)
	return c
}

// read takes what a config file says over what c has.
func (c *Config) read(root, path string, installed bool) {
	src, err := textpos.ReadText(path)
	if err != nil {
		return
	}
	config := phpparser.Parse(src, token.Latest).ReturnedArray()
	if config == nil {
		c.LocationsKnown = !installed
		return
	}
	for _, item := range config.Items {
		if item == nil {
			continue
		}
		key, ok := ast.StringValue(item.Key, src)
		if !ok {
			continue
		}
		switch key {
		case "class_namespace":
			if ns, ok := ast.StringValue(item.Value, src); ok && ns != "" {
				c.ClassNamespace = strings.Trim(ns, `\`)
			}
		case "view_path":
			if dir, ok := pathCall(root, item.Value, src); ok {
				c.ViewPath = dir
			}
		case "component_locations":
			if installed {
				c.Locations, c.LocationsKnown = locationDirs(root, item.Value, src)
			}
		case "component_namespaces":
			if installed {
				c.Namespaces = namespaceDirs(root, item.Value, src)
			}
		}
	}
}

func namespaceDirs(root string, value ast.Expr, src string) map[string]string {
	dirs := map[string]string{}
	if namespaces, ok := value.(*ast.Array); ok {
		for _, item := range namespaces.Items {
			name, named := itemKey(item, src)
			if !named {
				continue
			}
			if dir, ok := pathCall(root, item.Value, src); ok {
				dirs[name] = dir
			}
		}
	}
	return dirs
}

func locationDirs(root string, value ast.Expr, src string) ([]string, bool) {
	locations, ok := value.(*ast.Array)
	if !ok {
		return nil, false
	}
	dirs := make([]string, 0, len(locations.Items))
	for _, item := range locations.Items {
		if item == nil || item.Key != nil || item.Unpack {
			return nil, false
		}
		dir, ok := pathCall(root, item.Value, src)
		if !ok {
			return nil, false
		}
		dirs = append(dirs, dir)
	}
	return dirs, true
}

// pathCall reads a directory written as `resource_path('…')`, `app_path('…')`
// or `base_path('…')`.
func pathCall(root string, value ast.Expr, src string) (string, bool) {
	call, ok := value.(*ast.Call)
	if !ok || call.Args == nil || len(call.Args.Args) != 1 {
		return "", false
	}
	callee, ok := call.Callee.(*ast.ConstFetch)
	if !ok {
		return "", false
	}
	arg := call.Args.Args[0]
	if arg.Name != nil || arg.Unpack {
		return "", false
	}
	rel, ok := ast.StringValue(arg.Value, src)
	if !ok {
		return "", false
	}
	var base string
	switch token.FoldName(strings.TrimPrefix(callee.Name.Text(src), `\`)) {
	case "resource_path":
		base = filepath.Join(root, "resources")
	case "app_path":
		base = filepath.Join(root, "app")
	case "base_path":
		base = root
	default:
		return "", false
	}
	return filepath.Join(base, filepath.FromSlash(rel)), true
}

// ConventionView returns the path of the view Livewire renders for a class
// component with no render() method: its name under ClassNamespace, each
// part kebab-cased, under ViewPath (`App\Livewire\Comments\CommentSection`
// → views/livewire/comments/comment-section.blade.php). ok is false for a
// class outside ClassNamespace.
func (c Config) ConventionView(class string) (string, bool) {
	prefix := c.ClassNamespace + `\`
	if len(class) <= len(prefix) || !strings.EqualFold(class[:len(prefix)], prefix) {
		return "", false
	}
	parts := strings.Split(class[len(prefix):], `\`)
	for i, p := range parts {
		parts[i] = kebab(p)
	}
	return filepath.Join(c.ViewPath, filepath.Join(parts...)) + ".blade.php", true
}

// kebab is Laravel's Str::kebab: a dash before each upper-case letter that
// doesn't start the name, then lower case.
func kebab(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 4)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if 'A' <= c && c <= 'Z' {
			if i > 0 {
				b.WriteByte('-')
			}
			c += 'a' - 'A'
		}
		b.WriteByte(c)
	}
	return b.String()
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
