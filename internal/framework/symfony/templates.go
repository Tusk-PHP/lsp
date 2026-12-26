package symfony

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// Template is a Twig template a Symfony app can render: Name as render()
// takes it, such as `product/show.html.twig` or `@SyliusShop/cart/index.html.twig`,
// and the file it is.
type Template struct {
	Name string
	URI  string
}

// Templates lists the Twig templates of a Symfony app: the folders twig.paths
// adds, templates/, and each enabled bundle's templates under its
// `@Namespace`, which the app overrides in templates/bundles/<Bundle>/, and
// under `@!Namespace`, which names the bundle's own template past the
// override. What it reads is kept until FilesChanged reports a change that
// can add or remove a template, or Invalidate.
type Templates struct {
	rootPath string
	index    *symbols.Index
	set      atomic.Pointer[func() templateSet]
	// read is the last set read, to tell an edit to a known template from a
	// new or deleted one without reading the set again.
	read atomic.Pointer[templateSet]
}

type templateSet struct {
	names  []string // sorted
	byName map[string]string
	uris   map[string][]string // each file's names
	// globals are the variables twig.globals gives every template.
	globals []twigGlobal
}

const (
	templatesDir      = "templates"
	twigExtension     = ".twig"
	bundleSuffix      = "Bundle"
	bundleOverrideDir = "bundles"
)

func NewTemplates(rootPath string, index *symbols.Index) *Templates {
	t := &Templates{rootPath: rootPath, index: index}
	t.Invalidate()
	return t
}

// Invalidate forgets the templates read, after the installed packages
// changed.
func (t *Templates) Invalidate() {
	if t == nil {
		return
	}
	t.read.Store(nil)
	load := sync.OnceValue(func() templateSet {
		set := t.readSet()
		t.read.Store(&set)
		return set
	})
	t.set.Store(&load)
}

// FilesChanged forgets the templates read when one of paths, created,
// changed or deleted, is config/bundles.php, config/packages/twig.yaml or a
// Twig file that was created or deleted. Editing a template already known
// keeps them.
func (t *Templates) FilesChanged(paths []string) {
	if t == nil {
		return
	}
	bundles := filepath.Join(t.rootPath, "config", "bundles.php")
	twigConfig := twigConfigFile(t.rootPath)
	for _, path := range paths {
		if clean := filepath.Clean(path); clean == bundles || clean == twigConfig {
			t.Invalidate()
			return
		}
		if strings.HasSuffix(strings.ToLower(path), twigExtension) && !t.isKnownFile(path) {
			t.Invalidate()
			return
		}
	}
}

// isKnownFile reports whether path is a template in the last set read that
// is still there, so a change to it is an edit.
func (t *Templates) isKnownFile(path string) bool {
	set := t.read.Load()
	if set == nil || set.uris[symbols.PathToURI(path)] == nil {
		return false
	}
	_, err := os.Stat(path)
	return err == nil
}

func (t *Templates) loaded() templateSet {
	return (*t.set.Load())()
}

// TemplateWatchGlob matches the files Templates reads, so one created or
// deleted outside the editor is known.
const TemplateWatchGlob = "**/*" + twigExtension

// Matching returns the templates whose name starts with prefix, sorted by
// name. A bundle's own templates under `@!Namespace` are offered only once
// prefix starts with `@!`, as they repeat every bundle template.
func (t *Templates) Matching(prefix string) []Template {
	if t == nil {
		return nil
	}
	set := t.loaded()
	original := strings.HasPrefix(prefix, "@!")
	var matches []Template
	for i := sort.SearchStrings(set.names, prefix); i < len(set.names) && strings.HasPrefix(set.names[i], prefix); i++ {
		if !original && strings.HasPrefix(set.names[i], "@!") {
			continue
		}
		matches = append(matches, Template{Name: set.names[i], URI: set.byName[set.names[i]]})
	}
	return matches
}

// Find returns the template named name, or nil.
func (t *Templates) Find(name string) *Template {
	if t == nil || name == "" {
		return nil
	}
	uri, ok := t.loaded().byName[name]
	if !ok {
		return nil
	}
	return &Template{Name: name, URI: uri}
}

// NamesOf returns the names that render the template file at uri: none for
// a file that isn't a template, or whose names another file takes over.
func (t *Templates) NamesOf(uri string) []string {
	if t == nil {
		return nil
	}
	set := t.loaded()
	var names []string
	for _, name := range set.uris[uri] {
		if set.byName[name] == uri {
			names = append(names, name)
		}
	}
	return names
}

// Path writes the path of a file as the project's templates and PHP are
// shown: from the project's root, or whole outside it.
func (t *Templates) Path(uri string) string {
	path, err := symbols.URIToPath(uri)
	if err != nil {
		return uri
	}
	if t != nil && inside(t.rootPath, path) {
		path, _ = filepath.Rel(t.rootPath, path)
	}
	return filepath.ToSlash(path)
}

// globals are the variables twig.globals gives every template.
func (t *Templates) globals() []twigGlobal {
	if t == nil {
		return nil
	}
	return t.loaded().globals
}

func (t *Templates) readSet() templateSet {
	set := templateSet{byName: make(map[string]string), uris: make(map[string][]string)}
	add := func(dir, namespace string) {
		filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if namespace == "" && path == filepath.Join(dir, bundleOverrideDir) {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(d.Name(), twigExtension) {
				return nil
			}
			rel, err := filepath.Rel(dir, path)
			if err != nil {
				return nil
			}
			name := filepath.ToSlash(rel)
			if namespace != "" {
				name = "@" + namespace + "/" + name
			}
			uri := symbols.PathToURI(path)
			set.uris[uri] = append(set.uris[uri], name)
			if _, seen := set.byName[name]; !seen {
				set.byName[name] = uri
				set.names = append(set.names, name)
			}
			return nil
		})
	}
	twig := readTwigConfig(t.rootPath)
	set.globals = twig.globals
	// Symfony adds twig.paths first, so a name they hold wins.
	for _, p := range twig.paths {
		add(p.dir, p.namespace)
	}
	appTemplates := filepath.Join(t.rootPath, templatesDir)
	add(appTemplates, "")
	if t.index == nil {
		sort.Strings(set.names)
		return set
	}
	for _, b := range Bundles(t.rootPath, t.index.GrammarOf) {
		name := ast.LastSegment(b.Class)
		namespace := strings.TrimSuffix(name, bundleSuffix)
		add(filepath.Join(appTemplates, bundleOverrideDir, name), namespace)
		for _, dir := range t.bundleTemplateDirs(b.Class) {
			add(dir, namespace)
			add(dir, "!"+namespace)
		}
	}
	sort.Strings(set.names)
	return set
}

// bundleTemplateDirs are where the bundle class keeps its templates:
// templates/ and Resources/views/ in the bundle's directory, which is the
// one above src/ for a bundle whose class is in src/.
func (t *Templates) bundleTemplateDirs(class string) []string {
	if t.index == nil {
		return nil
	}
	sym := t.index.Lookup(class)
	if sym == nil || !sym.Kind.IsClassLike() {
		return nil
	}
	path, err := symbols.URIToPath(sym.URI)
	if err != nil {
		return nil
	}
	dir := filepath.Dir(path)
	dirs := []string{filepath.Join(dir, templatesDir), filepath.Join(dir, "Resources", "views")}
	if filepath.Base(dir) == "src" {
		parent := filepath.Dir(dir)
		dirs = append(dirs, filepath.Join(parent, templatesDir), filepath.Join(parent, "Resources", "views"))
	}
	return dirs
}

// Template names are the first argument of these methods, on a receiver of
// one of these types or a subtype.
var templateNameMethods = map[string][]string{
	`Symfony\Bundle\FrameworkBundle\Controller\AbstractController`: {"render", "renderView", "renderBlock", "renderBlockView", "stream"},
	`Twig\Environment`:                        {"render", "display", "load", "resolveTemplate"},
	`Symfony\Bridge\Twig\Mime\TemplatedEmail`: {"htmlTemplate", "textTemplate"},
}

const templateAttribute = `Symfony\Bridge\Twig\Attribute\Template`

// TemplateNameArg reports whether arg is a Twig template name string: the first
// argument of a controller's render(), renderView(), renderBlock(),
// renderBlockView() or stream(), of Twig's Environment render(), display(),
// load() or resolveTemplate(), of a TemplatedEmail's htmlTemplate() or
// textTemplate(), or of #[Template]. receiverClasses gives the classes a
// method call's receiver may be; resolveClass the attribute's class as written.
func TemplateNameArg(index *symbols.Index, arg ast.CallArg, receiverClasses func(ast.Expr) []string, resolveClass func(string) string) bool {
	if arg.InArray || arg.Value != ast.ArgString {
		return false
	}
	if arg.Attribute {
		return (arg.Index == 0 && arg.Name == "" || arg.Name == "template") &&
			resolveClass != nil && token.EqualFold(strings.TrimPrefix(resolveClass(arg.Class), `\`), templateAttribute)
	}
	if arg.Index != 0 || arg.Name != "" || arg.Receiver == nil || arg.Static || receiverClasses == nil {
		return false
	}
	if !isTemplateMethod(arg.Method) {
		return false
	}
	return hasTemplateMethod(index, receiverClasses(arg.Receiver), arg.Method)
}

// isTemplateMethod reports whether a method of any class with this name takes
// a template name.
func isTemplateMethod(method string) bool {
	for _, methods := range templateNameMethods {
		if slices.Contains(methods, method) {
			return true
		}
	}
	return false
}

// hasTemplateMethod reports whether a method of one of classes takes a template
// name.
func hasTemplateMethod(index *symbols.Index, classes []string, method string) bool {
	for owner, methods := range templateNameMethods {
		if slices.Contains(methods, method) && index.AnySubtypeOf(classes, owner) {
			return true
		}
	}
	return false
}
