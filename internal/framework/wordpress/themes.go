package wordpress

import (
	"cmp"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// themesDir is the folder WordPress keeps themes in, one folder each.
const themesDir = "themes"

const phpExtension = ".php"

// Themes knows the PHP files of the project's themes, which are the templates
// get_template_part() and locate_template() look for. Whether a folder is a
// theme, and whose child it is, is read from its style.css when a template is
// asked for.
type Themes struct {
	root string
	// alone is set when the project is itself a theme.
	alone bool

	mu sync.RWMutex
	// files holds, by theme folder, its PHP files' paths in it.
	files map[string]map[string]struct{}
}

// NewThemes returns the themes of the project at root, with no files yet.
func NewThemes(root string) *Themes {
	_, alone := themeParent(root)
	return &Themes{root: filepath.ToSlash(filepath.Clean(root)), alone: alone, files: map[string]map[string]struct{}{}}
}

// AddFile notes that the project has the PHP file at uri.
func (t *Themes) AddFile(uri string) {
	dir, name := t.split(uri)
	if dir == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.files[dir] == nil {
		t.files[dir] = map[string]struct{}{}
	}
	t.files[dir][name] = struct{}{}
}

// RemoveFile forgets the file at uri.
func (t *Themes) RemoveFile(uri string) {
	dir, name := t.split(uri)
	if dir == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.files[dir], name)
	if len(t.files[dir]) == 0 {
		delete(t.files, dir)
	}
}

// split returns the folder that would be the theme the file at uri is in, and
// the file's path in it. dir is "" for a file outside any themes folder.
func (t *Themes) split(uri string) (dir, name string) {
	if t == nil {
		return "", ""
	}
	p, err := symbols.URIToPath(uri)
	if err != nil {
		return "", ""
	}
	rel, inside := strings.CutPrefix(filepath.ToSlash(p), t.root+"/")
	if !inside {
		return "", ""
	}
	if t.alone {
		return t.root, rel
	}
	before, after, found := strings.Cut("/"+rel, "/"+themesDir+"/")
	theme, name, nested := strings.Cut(after, "/")
	if !found || !nested {
		return "", ""
	}
	return t.root + before + "/" + themesDir + "/" + theme, name
}

// themeParent reads the style.css of a folder: ok is set when it makes the
// folder a theme, and parent is the folder name of the theme it's a child of.
func themeParent(dir string) (parent string, ok bool) {
	style := filepath.Join(filepath.FromSlash(dir), "style.css")
	if !hasHeader(style, "Theme Name") {
		return "", false
	}
	return headerValue(style, "Template"), true
}

// themeFiles are the files of one theme.
type themeFiles struct {
	dir, parent string
	files       map[string]struct{}
}

func (f themeFiles) has(name string) bool {
	_, ok := f.files[name]
	return ok
}

// lookIn returns the themes WordPress looks for a template in when the file at
// uri asks for it, in its order: a child theme before its parent. For a file
// of a theme with one child, that is the child too, as it's the one that runs
// it. A file outside the themes, as a plugin's, may run with any of them.
func (t *Themes) lookIn(uri string) []themeFiles {
	dir, _ := t.split(uri)
	t.mu.RLock()
	all := make([]themeFiles, 0, len(t.files))
	for d, files := range t.files {
		all = append(all, themeFiles{dir: d, files: maps.Clone(files)})
	}
	t.mu.RUnlock()

	themes := all[:0]
	for _, f := range all {
		if parent, ok := themeParent(f.dir); ok {
			f.parent = parent
			themes = append(themes, f)
		}
	}
	slices.SortFunc(themes, func(a, b themeFiles) int {
		if a.parent != "" != (b.parent != "") {
			if a.parent != "" {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.dir, b.dir)
	})
	at := slices.IndexFunc(themes, func(f themeFiles) bool { return f.dir == dir })
	if at < 0 {
		return themes
	}
	own := themes[at]
	var children, parents []themeFiles
	for _, f := range themes {
		switch {
		case path.Dir(f.dir) != path.Dir(own.dir):
		case f.parent == path.Base(own.dir):
			children = append(children, f)
		case path.Base(f.dir) == own.parent:
			parents = append(parents, f)
		}
	}
	if len(children) != 1 {
		children = nil
	}
	return slices.Concat(children, []themeFiles{own}, parents)
}

// TemplateArg is the string at the cursor that names a template: all or a
// part of it in get_template_part(), or its file in locate_template().
type TemplateArg struct {
	partial string // what is written before the cursor
	names   []string
	kind    templateArgKind
	slug    string // for a part's name: the slug it's added to
}

type templateArgKind int

const (
	templateFile templateArgKind = iota // locate_template('parts/content.php')
	templateSlug                        // get_template_part('parts/content')
	templateName                        // get_template_part('parts/content', 'page')
)

// Partial is what is written before the cursor.
func (a TemplateArg) Partial() string {
	return a.partial
}

// TemplateArg recognizes the argument that names a template of the theme.
func (t *Themes) TemplateArg(arg ast.CallArg) (TemplateArg, bool) {
	call, ok := arg.Call.(*ast.Call)
	if t == nil || !ok || arg.Value != ast.ArgString {
		return TemplateArg{}, false
	}
	is := func(position int, name string) bool {
		return arg.Name == name || arg.Name == "" && arg.Index == position
	}
	out := TemplateArg{partial: arg.Partial}
	switch token.FoldName(arg.Function) {
	case "locate_template":
		out.names = []string{arg.Text}
		return out, is(0, "template_names")
	case "get_template_part":
		slug := argument(arg.Source(), call.Args.Args, 0, "slug")
		name := argument(arg.Source(), call.Args.Args, 1, "name")
		text, written := ast.StringValue(slug, arg.Source())
		if written && text != "" {
			out.names = partNames([]string{text}, name, arg.Source())
		}
		if arg.InArray {
			return TemplateArg{}, false
		}
		if is(0, "slug") {
			out.kind = templateSlug
			return out, true
		}
		out.kind, out.slug = templateName, text
		return out, is(1, "name")
	}
	return TemplateArg{}, false
}

// Find returns the file WordPress loads for a template the file at uri names.
func (t *Themes) Find(uri string, arg TemplateArg) (string, bool) {
	themes := t.lookIn(uri)
	for _, name := range arg.names {
		name = strings.TrimLeft(name, "/")
		for _, theme := range themes {
			if theme.has(name) {
				return symbols.PathToURI(filepath.FromSlash(theme.dir + "/" + name)), true
			}
		}
	}
	return "", false
}

// Template is a template as a call may name it. File is its path in the
// theme, with a `*` for a slug that only names the start of several.
type Template struct {
	Name, File string
}

// Matching returns the templates the string at the cursor in the file at uri
// may name, starting with what is written before the cursor, sorted.
func (t *Themes) Matching(uri string, arg TemplateArg) []Template {
	found := map[string]string{}           // name → file
	starts := map[string]map[string]bool{} // what the names start with up to a `-` → the files
	for _, theme := range t.lookIn(uri) {
		for file := range theme.files {
			name := strings.TrimSuffix(file, phpExtension)
			switch arg.kind {
			case templateFile:
				found[file] = file
			case templateName:
				if rest, ok := strings.CutPrefix(name, strings.TrimLeft(arg.slug, "/")+"-"); ok && arg.slug != "" && !strings.Contains(rest, "/") {
					found[rest] = file
				}
			case templateSlug:
				if file == "functions.php" {
					continue
				}
				found[name] = file
				for i := strings.LastIndexByte(name, '/') + 2; i < len(name); i++ {
					if name[i] != '-' {
						continue
					}
					if starts[name[:i]] == nil {
						starts[name[:i]] = map[string]bool{}
					}
					starts[name[:i]][file] = true
				}
			}
		}
	}
	for slug, files := range starts {
		if _, ok := found[slug]; !ok && len(files) > 1 {
			found[slug] = slug + "-*" + phpExtension
		}
	}
	var out []Template
	for name, file := range found {
		if strings.HasPrefix(name, arg.partial) {
			out = append(out, Template{Name: name, File: file})
		}
	}
	slices.SortFunc(out, func(a, b Template) int { return cmp.Compare(a.Name, b.Name) })
	return out
}
