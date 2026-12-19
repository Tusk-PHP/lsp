package symfony

import (
	"strings"
	"sync"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/php/ast"
	phpparser "github.com/Tusk-PHP/lsp/internal/php/parser"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// FormOption is an option a form type accepts: its name, the class whose
// configureOptions() defines it, and where.
type FormOption struct {
	Name  string
	Class string
	URI   string
	Range textpos.Range
}

// FormTypes knows the options Symfony form types accept. A type's options
// are the ones its configureOptions() defines (setDefaults, setDefault,
// setDefined, setRequired, define), with its parent classes', those of the
// type getParent() names and so on up to FormType, and those of the type
// extensions whose getExtendedTypes() names any of them.
//
// What a file declares is read once, when a type in it is first asked for,
// and kept until the file changes: UpdateFile forgets it, as Invalidate
// forgets everything. Only form types and their extensions are kept.
type FormTypes struct {
	index *symbols.Index
	read  func(uri string) (string, error)

	mu    sync.Mutex
	files map[string]map[string]formClass // by URI, then folded class name
	// extensions are the type extensions by the folded name of each type
	// they extend, found once from the index's implementors.
	extensions map[string][]string
	// gen counts changes, so what was read before one isn't stored after it.
	gen uint64
}

// formClass is what one class declares for forms.
type formClass struct {
	options []FormOption
	// parent is the form type getParent() returns, when the class declares
	// getParent(); declaresParent tells a `return null` from no method.
	parent         string
	declaresParent bool
	extended       []string
}

const (
	formTypeInterfaceFQN  = `Symfony\Component\Form\FormTypeInterface`
	formExtensionFQN      = `Symfony\Component\Form\FormTypeExtensionInterface`
	formTypeFQN           = `Symfony\Component\Form\Extension\Core\Type\FormType`
	formBuilderFQN        = `Symfony\Component\Form\FormBuilderInterface`
	formFQN               = `Symfony\Component\Form\FormInterface`
	formFactoryFQN        = `Symfony\Component\Form\FormFactoryInterface`
	abstractControllerFQN = `Symfony\Bundle\FrameworkBundle\Controller\AbstractController`
	formTypeChainLimit    = 32
)

// optionDefiningMethods are the OptionsResolver methods that define an
// option, lowercased.
var optionDefiningMethods = map[string]bool{"setdefaults": true, "setdefault": true, "setdefined": true, "setrequired": true, "define": true}

// NewFormTypes returns FormTypes that read class sources with read.
func NewFormTypes(index *symbols.Index, read func(uri string) (string, error)) *FormTypes {
	return &FormTypes{index: index, read: read, files: make(map[string]map[string]formClass)}
}

// UpdateFile forgets what uri declares after it changed, and the type
// extensions found, as uri may now declare one.
func (f *FormTypes) UpdateFile(uri string) {
	if f == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gen++
	delete(f.files, uri)
	f.extensions = nil
}

// Invalidate forgets everything, as after the installed packages changed.
func (f *FormTypes) Invalidate() {
	if f == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.files = make(map[string]map[string]formClass)
	f.extensions = nil
	f.gen++
}

// IsFormType reports whether fqn is a form type.
func (f *FormTypes) IsFormType(fqn string) bool {
	return f != nil && f.index.IsSubtypeOf(fqn, formTypeInterfaceFQN)
}

// Options returns the options form type fqn accepts, one per name, the
// nearest definition first: the type's own before its parent's.
func (f *FormTypes) Options(fqn string) []FormOption {
	if !f.IsFormType(fqn) {
		return nil
	}
	extensions := f.extensionsByType()
	var out []FormOption
	seen := make(map[string]bool)
	add := func(options []FormOption) {
		for _, o := range options {
			if !seen[o.Name] {
				seen[o.Name] = true
				out = append(out, o)
			}
		}
	}
	visited := make(map[string]bool)
	for t := strings.TrimPrefix(fqn, `\`); t != "" && len(visited) < formTypeChainLimit; {
		key := token.FoldName(t)
		if visited[key] {
			break
		}
		visited[key] = true
		parent, declared := "", false
		for _, c := range f.classChain(t) {
			add(c.options)
			if !declared && c.declaresParent {
				parent, declared = c.parent, true
			}
		}
		for _, ext := range extensions[key] {
			for _, c := range f.classChain(ext) {
				add(c.options)
			}
		}
		t = parent
	}
	return out
}

// classChain is what class fqn and its parent classes declare,
// nearest first.
func (f *FormTypes) classChain(fqn string) []formClass {
	var chain []formClass
	for c := fqn; c != "" && len(chain) < formTypeChainLimit; {
		sym := f.index.Lookup(c)
		if sym == nil || sym.Kind != symbols.KindClass {
			break
		}
		chain = append(chain, f.file(sym.URI)[token.FoldName(sym.FQN)])
		c = strings.TrimPrefix(sym.Extends(), `\`)
	}
	return chain
}

// extensionsByType maps each form type to the type extensions extending
// it. The map is shared: don't modify it.
func (f *FormTypes) extensionsByType() map[string][]string {
	f.mu.Lock()
	extensions, gen := f.extensions, f.gen
	f.mu.Unlock()
	if extensions != nil {
		return extensions
	}
	extensions = make(map[string][]string)
	for _, ext := range f.index.Implementations(formExtensionFQN) {
		sym := f.index.Lookup(ext)
		if sym == nil || sym.Kind != symbols.KindClass || sym.IsAbstract() {
			continue
		}
		for _, c := range f.classChain(ext) {
			if len(c.extended) == 0 {
				continue
			}
			for _, t := range c.extended {
				key := token.FoldName(t)
				extensions[key] = append(extensions[key], sym.FQN)
			}
			break
		}
	}
	f.mu.Lock()
	if f.gen == gen {
		f.extensions = extensions
	}
	f.mu.Unlock()
	return extensions
}

// file is what the classes of uri declare, read outside the lock.
func (f *FormTypes) file(uri string) map[string]formClass {
	f.mu.Lock()
	classes, ok := f.files[uri]
	gen := f.gen
	f.mu.Unlock()
	if ok {
		return classes
	}
	if src, err := f.read(uri); err == nil && mayDeclareFormClass(src) {
		classes = formClassesIn(uri, src, f.index.GrammarOf(uri))
	}
	if classes == nil {
		classes = map[string]formClass{}
	}
	f.mu.Lock()
	if f.gen == gen {
		f.files[uri] = classes
	}
	f.mu.Unlock()
	return classes
}

func mayDeclareFormClass(src string) bool {
	return strings.Contains(src, "configureOptions") || strings.Contains(src, "getParent") || strings.Contains(src, "getExtendedTypes")
}

func formClassesIn(uri, src string, grammars phpparser.GrammarRange) map[string]formClass {
	file, decls := parser.FileNodeWithClassDecls(src, parser.ParseTreeIn(src, grammars))
	if file == nil {
		return nil
	}
	r := formReader{uri: uri, src: src, file: file, lines: ast.NewLines(src)}
	classes := make(map[string]formClass, len(decls))
	for i, decl := range decls {
		cls := file.Classes[i]
		r.ns = cls.Namespace
		var fc formClass
		for _, member := range decl.Members {
			m, ok := member.(*ast.Method)
			if !ok || m.Name == nil || m.Body == nil {
				continue
			}
			switch token.FoldName(m.Name.Bounds().Text(src)) {
			case "configureoptions":
				fc.options = r.options(cls.FullName, m.Body)
			case "getparent":
				fc.parent, fc.declaresParent = r.parent(m.Body), true
			case "getextendedtypes":
				fc.extended = r.classNames(m.Body)
			}
		}
		if len(fc.options) > 0 || fc.declaresParent || len(fc.extended) > 0 {
			classes[token.FoldName(cls.FullName)] = fc
		}
	}
	return classes
}

type formReader struct {
	uri   string
	src   string
	file  *parser.FileNode
	ns    *parser.NamespaceNode
	lines ast.Lines
}

// options reads the options a configureOptions() body defines on any
// receiver: the resolver it is given, or one chained from it.
func (r formReader) options(class string, body *ast.Block) []FormOption {
	var out []FormOption
	ast.Walk(body, func(n ast.Node) bool {
		call, ok := n.(*ast.MethodCall)
		if !ok || call.Args == nil || len(call.Args.Args) == 0 {
			return true
		}
		method := token.FoldName(ast.MethodName(r.src, call))
		if !optionDefiningMethods[method] {
			return true
		}
		first := call.Args.Args[0].Value
		switch value := first.(type) {
		case *ast.Array:
			for _, item := range value.Items {
				if item == nil {
					continue
				}
				name := item.Value // setDefined(['a', 'b'])
				if method == "setdefaults" {
					name = item.Key // setDefaults(['a' => 1])
				}
				out = r.option(out, class, name)
			}
		default:
			if method != "setdefaults" {
				out = r.option(out, class, first)
			}
		}
		return true
	})
	return out
}

func (r formReader) option(out []FormOption, class string, e ast.Expr) []FormOption {
	if e == nil {
		return out
	}
	name, ok := ast.StringValue(e, r.src)
	if !ok || name == "" {
		return out
	}
	span := e.Bounds()
	startLine, startCol := r.lines.Position(span.Start)
	endLine, endCol := r.lines.Position(span.End)
	return append(out, FormOption{
		Name:  name,
		Class: class,
		URI:   r.uri,
		Range: textpos.Range{Start: textpos.Position{Line: startLine, Character: startCol}, End: textpos.Position{Line: endLine, Character: endCol}},
	})
}

// parent reads the form type a getParent() body returns: the first
// `return X::class` or `return 'X'`, or "" for `return null`.
func (r formReader) parent(body *ast.Block) string {
	parent := ""
	ast.Walk(body, func(n ast.Node) bool {
		ret, ok := n.(*ast.Return)
		if !ok || parent != "" {
			return parent == ""
		}
		if name, ok := ast.StringValue(ret.Value, r.src); ok {
			parent = strings.TrimPrefix(name, `\`)
		} else if name := r.className(ret.Value); name != "" {
			parent = name
		}
		return false
	})
	return parent
}

// classNames reads every `X::class` in a getExtendedTypes() body.
func (r formReader) classNames(body *ast.Block) []string {
	var out []string
	ast.Walk(body, func(n ast.Node) bool {
		if e, ok := n.(ast.Expr); ok {
			if name := r.className(e); name != "" {
				out = append(out, name)
				return false
			}
		}
		return true
	})
	return out
}

func (r formReader) className(e ast.Expr) string {
	fetch, ok := e.(*ast.ClassConstFetch)
	if !ok || !token.EqualFold(fetch.Name.Bounds().Text(r.src), "class") {
		return ""
	}
	class, ok := fetch.Class.(*ast.ConstFetch)
	if !ok || class.Name == nil {
		return ""
	}
	name := class.Name.Bounds().Text(r.src)
	switch token.FoldName(name) {
	case "self", "static", "parent":
		return ""
	}
	return strings.TrimPrefix(r.ns.ResolveClassName(name), `\`)
}

// FormOptionsArg reports the form type whose options the array argument
// arg is, when the cursor is on one of its keys: the options of
// `$builder->add('name', TextType::class, [...])`, of
// `$this->createForm(PostType::class, $post, [...])` and the other calls
// that create a form of a given type. A call whose type argument isn't a
// class constant, such as add() with a guessed type, gives no type.
// resolveClass resolves a class name as written in the file.
func FormOptionsArg(index *symbols.Index, arg ast.CallArg, receiverType func(ast.Expr) string, resolveClass func(string) string) (string, bool) {
	if !arg.ArrayKey || arg.Name != "" || arg.Static || arg.Receiver == nil {
		return "", false
	}
	receiver := receiverType(arg.Receiver)
	typeAt := -1
	switch token.FoldName(arg.Method) {
	case "add", "create":
		if arg.Index == 2 && isSubtype(index, receiver, formBuilderFQN, formFQN) {
			typeAt = 1
		} else if token.EqualFold(arg.Method, "create") && arg.Index == 2 && isSubtype(index, receiver, formFactoryFQN) {
			typeAt = 0
		}
	case "createbuilder":
		if arg.Index == 2 && isSubtype(index, receiver, formFactoryFQN) {
			typeAt = 0
		}
	case "createnamed", "createnamedbuilder":
		if arg.Index == 3 && isSubtype(index, receiver, formFactoryFQN) {
			typeAt = 1
		}
	case "createform":
		if arg.Index == 2 && isSubtype(index, receiver, abstractControllerFQN) {
			typeAt = 0
		}
	case "createformbuilder":
		if arg.Index == 1 && isSubtype(index, receiver, abstractControllerFQN) {
			return formTypeFQN, true
		}
	}
	if typeAt < 0 {
		return "", false
	}
	fetch, ok := arg.Arg(typeAt).(*ast.ClassConstFetch)
	if !ok {
		return "", false
	}
	class, ok := fetch.Class.(*ast.ConstFetch)
	if !ok || class.Name == nil {
		return "", false
	}
	name := resolveClass(class.Name.Bounds().Text(arg.Source()))
	return strings.TrimPrefix(name, `\`), name != ""
}

func isSubtype(index *symbols.Index, fqn string, parents ...string) bool {
	fqn = strings.TrimPrefix(fqn, `\`)
	if fqn == "" {
		return false
	}
	for _, parent := range parents {
		if token.EqualFold(fqn, parent) || index.IsSubtypeOf(fqn, parent) {
			return true
		}
	}
	return false
}
