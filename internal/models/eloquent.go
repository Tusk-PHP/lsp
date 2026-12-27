package models

import (
	"slices"
	"strings"

	frameworklaravel "github.com/Tusk-PHP/lsp/internal/framework/laravel"
	"github.com/Tusk-PHP/lsp/internal/indexing"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/lsp/internal/types"
	"github.com/Tusk-PHP/parser/ast"
	phpparser "github.com/Tusk-PHP/parser/parser"
	"github.com/Tusk-PHP/parser/token"
)

// eloquentStaticForwards are static methods injected on Eloquent models that
// no class declares: the SoftDeletes scope adds them to the builder at
// runtime. Everything else a model forwards to its query builder (where(),
// find(), first(), orderBy(), …) is looked up on the builder itself, through
// the Model → Builder<static> call forward the Laravel framework registers
// (framework/laravel.CallForwards). Return types use {MODEL} for the model.
var eloquentStaticForwards = []struct {
	name       string
	returnType string
	params     []symbols.ParamInfo
}{
	{"withTrashed", frameworklaravel.EloquentBuilder + "<{MODEL}>", nil},
	{"onlyTrashed", frameworklaravel.EloquentBuilder + "<{MODEL}>", nil},
}

// AnalyzeEloquentModels scans all classes extending Eloquent Model and injects
// virtual properties for relations, accessors and attribute casts. Model
// files are read and parsed on the indexing worker pool; the members are
// injected on the caller, one model at a time, in class name order.
//
// The text read is the one the index has, the editor's for an open file. A
// file edited or removed after it was read is left alone: whoever indexes a
// file while this runs analyses it with AnalyzeModelFile.
//
// dependsOn, when not nil, is called with the classes the attribute cast
// types of each file's models were read from, once per model with those of
// the file's models so far.
func AnalyzeEloquentModels(index *symbols.Index, rootPath string, dependsOn func(uri string, classes []string)) {
	dependencies := map[string][]string{}
	descendants := index.GetDescendants(frameworklaravel.EloquentModel)
	slices.SortFunc(descendants, func(a, b *symbols.Symbol) int { return strings.Compare(a.FQN, b.FQN) })
	indexing.InOrder(indexing.Workers(), func(submit func(func() func())) {
		for _, model := range descendants {
			submit(func() func() {
				source := readModelSource(index, model)
				return func() {
					classes, current := analyzeReadModel(index, model, source)
					if !current || dependsOn == nil {
						return
					}
					dependencies[model.URI] = append(dependencies[model.URI], classes...)
					dependsOn(model.URI, dependencies[model.URI])
				}
			})
		}
	})
}

// analyzeReadModel injects the members of model from source, read before. It
// does nothing, and current is false, when the file was indexed with other
// text since.
func analyzeReadModel(index *symbols.Index, model *symbols.Symbol, source modelSource) (dependsOn []string, current bool) {
	if !isIndexedText(index, model.URI, source.src) {
		return nil, false
	}
	injectEloquentStaticMethods(index, model)
	return analyzeModelSource(index, model, source), true
}

// isIndexedText reports whether text, which the index gave for uri, is still
// the text it has. A vendor file, which only an update of the dependencies
// changes, isn't read from disk again to tell.
func isIndexedText(index *symbols.Index, uri, text string) bool {
	return index.IsVendorFile(uri) || index.GetFileSource(uri) == text
}

// injectEloquentStaticMethods adds common Builder methods as virtual static
// methods on the model class, mimicking __callStatic forwarding.
func injectEloquentStaticMethods(index *symbols.Index, model *symbols.Symbol) {
	for _, m := range eloquentStaticForwards {
		// Skip if already exists (from IDE helper or real declaration)
		if index.Lookup(model.FQN+"::"+m.name) != nil {
			continue
		}

		retType := m.returnType
		if retType == "static" {
			retType = model.FQN
		}
		// Replace {MODEL} placeholder with the actual model FQN
		retType = strings.ReplaceAll(retType, "{MODEL}", model.FQN)

		index.AddVirtualMember(model.FQN, &symbols.Symbol{
			Name:       m.name,
			FQN:        model.FQN + "::" + m.name,
			Kind:       symbols.KindMethod,
			URI:        model.URI,
			Visibility: symbols.VisibilityPublic,
			Flags:      symbols.FlagStatic | symbols.FlagVirtual,
			ReturnType: types.Share(retType),
			Params:     m.params,
			DocComment: "Eloquent query builder method",
		})
	}
}

// readModelSource parses the indexed text of the file that declares model. It
// changes no index state, so it runs on an indexing worker.
func readModelSource(index *symbols.Index, model *symbols.Symbol) modelSource {
	return newModelSource(index.GetFileSource(model.URI), index.GrammarOf(model.URI))
}

type modelSource struct {
	src        string
	file       *parser.FileNode
	classDecls []*ast.ClassDecl
}

func newModelSource(source string, grammars phpparser.GrammarRange) modelSource {
	file, classDecls := parser.FileNodeWithClassDecls(source, parser.ParseTreeIn(source, grammars))
	return modelSource{src: source, file: file, classDecls: classDecls}
}

func (m modelSource) class(fqn string) (*parser.ClassNode, *ast.ClassDecl, map[string]*ast.Method) {
	if m.file == nil {
		return nil, nil, nil
	}
	for i := range m.file.Classes {
		if m.file.Classes[i].FullName != fqn {
			continue
		}
		methods := map[string]*ast.Method{}
		for _, member := range m.classDecls[i].Members {
			if method, ok := member.(*ast.Method); ok && method.Name != nil {
				methods[method.Name.Bounds().Text(m.src)] = method
			}
		}
		return &m.file.Classes[i], m.classDecls[i], methods
	}
	return nil, nil, nil
}

func (m modelSource) resolve(name string) string {
	return resolveWithUses(name, m.file.Namespace, m.file.Uses)
}

type modelRelationMethod struct {
	kind    string
	target  string
	through string
	class   string
}

func (m modelSource) relation(method parser.MethodNode, decl *ast.Method) (modelRelationMethod, bool) {
	kind := shortClassName(method.ReturnType.Name)
	if !frameworklaravel.IsRelationType(kind) {
		kind = ""
	}
	call, callKind := m.relationCall(decl)
	if kind == "" && (method.ReturnType.Name == "" || method.ReturnType.Name == "mixed") {
		kind = callKind
	}
	if kind == "" {
		return modelRelationMethod{}, false
	}
	relation := modelRelationMethod{kind: kind}
	if call != nil {
		relation.target = m.classArgument(call, 0)
		relation.through = m.classArgument(call, 1)
		relation.class = relationClass(callKind)
	}
	return relation, true
}

func (m modelSource) relatedClass(e ast.Expr) string {
	if name, ok := ast.StringValue(e, m.src); ok {
		return strings.TrimPrefix(name, "\\")
	}
	fetch, ok := e.(*ast.ClassConstFetch)
	if !ok {
		return ""
	}
	return m.classConst(fetch)
}

func (m modelSource) classArgument(call *ast.MethodCall, position int) string {
	if len(call.Args.Args) <= position {
		return ""
	}
	return m.relatedClass(call.Args.Args[position].Value)
}

func (m modelSource) classConst(fetch *ast.ClassConstFetch) string {
	if !token.EqualFold(m.text(fetch.Name), "class") {
		return ""
	}
	class, ok := fetch.Class.(*ast.ConstFetch)
	if !ok || class.Name == nil {
		return ""
	}
	return m.resolve(m.text(class.Name))
}

func (r modelRelationMethod) returnType(declaring string) string {
	if r.class == "" {
		return ""
	}
	fqn := frameworklaravel.EloquentRelations + r.class
	switch {
	case r.target == "":
		return fqn
	case throughRelations[r.class]:
		if r.through == "" {
			return fqn
		}
		return fqn + "<" + r.target + ", " + r.through + ", " + declaring + ">"
	default:
		return fqn + "<" + r.target + ", " + declaring + ">"
	}
}

func (m modelSource) text(n ast.Node) string {
	return n.Bounds().Text(m.src)
}

func (m modelSource) relationCall(decl *ast.Method) (*ast.MethodCall, string) {
	if decl == nil || decl.Body == nil {
		return nil, ""
	}
	var found *ast.MethodCall
	var kind string
	ast.Walk(decl.Body, func(n ast.Node) bool {
		if found != nil {
			return false
		}
		call, ok := n.(*ast.MethodCall)
		if !ok {
			return true
		}
		name, named := call.Name.(*ast.IdentifierExpr)
		owner, isVar := call.Object.(*ast.Variable)
		if !named || !isVar || m.text(owner) != "$this" {
			return true
		}
		if k, ok := frameworklaravel.RelationTypeCalled(m.text(name)); ok {
			found, kind = call, k
			return false
		}
		return true
	})
	return found, kind
}

func relationClass(kind string) string {
	if kind == "MorphedByMany" {
		return "MorphToMany"
	}
	return kind
}

var throughRelations = map[string]bool{"HasOneThrough": true, "HasManyThrough": true}

// analyzeModelSource injects the relations, accessors and attribute casts
// model declares in source, the text of the file that declares it, and
// returns the classes its cast types were read from.
func analyzeModelSource(index *symbols.Index, model *symbols.Symbol, source modelSource) []string {
	classNode, decl, decls := source.class(model.FQN)
	if classNode == nil {
		return nil
	}
	injectModelCollection(index, model, source, classNode, decls)
	for _, method := range classNode.Methods {
		if relation, ok := source.relation(method, decls[method.Name]); ok {
			injectRelation(index, model, method.Name, methodNameRange(method), relation)
			if returnType := relation.returnType(model.FQN); returnType != "" && method.ReturnType.Name == "" && !hasDocReturn(method) {
				index.RefineMethodReturnType(model.FQN+"::"+method.Name, returnType)
			}
			continue
		}
		if name, ok := legacyAccessorName(method.Name); ok {
			propName := "$" + frameworklaravel.Snake(name)
			retType := method.ReturnType.Name
			if retType == "" && method.DocComment != "" {
				if doc := parser.ParseDocBlock(method.DocComment); doc.Return.Type != "" {
					retType = doc.Return.Type
				}
			}
			addModelProperty(index, model, &symbols.Symbol{
				Name:       propName,
				FQN:        model.FQN + "::" + propName,
				Kind:       symbols.KindProperty,
				URI:        model.URI,
				Visibility: symbols.VisibilityPublic,
				Type:       types.Share(source.resolve(retType)),
				Flags:      symbols.FlagVirtual,
				DocComment: frameworklaravel.AccessorDocPrefix + method.Name + "()",
				Range:      methodNameRange(method),
			})
			continue
		}
		if source.resolve(method.ReturnType.Name) == frameworklaravel.EloquentAttribute {
			propName := "$" + frameworklaravel.Snake(method.Name)
			addModelProperty(index, model, &symbols.Symbol{
				Name:       propName,
				FQN:        model.FQN + "::" + propName,
				Kind:       symbols.KindProperty,
				URI:        model.URI,
				Visibility: symbols.VisibilityPublic,
				Type:       types.Share(source.attributeType(method, decls[method.Name])),
				Flags:      symbols.FlagVirtual,
				DocComment: frameworklaravel.AccessorDocPrefix + method.Name + "()",
				Range:      methodNameRange(method),
			})
		}
	}
	return injectCasts(index, model, source, decl, decls)
}

// addModelProperty adds a property made from one of model's methods. It takes
// the place of one a database column gave the model, which comes first when
// the columns are added while an edit to the model is analysed.
func addModelProperty(index *symbols.Index, model, property *symbols.Symbol) {
	if existing := index.Lookup(property.FQN); existing != nil && isColumnProperty(existing) {
		index.RemoveVirtualMember(property.FQN)
	}
	index.AddVirtualMember(model.FQN, property)
}

const modelCollectionFactory = "newCollection"

func injectModelCollection(index *symbols.Index, model *symbols.Symbol, source modelSource, classNode *parser.ClassNode, decls map[string]*ast.Method) {
	for _, method := range classNode.Methods {
		if method.Name != modelCollectionFactory {
			continue
		}
		if class := source.newedClass(decls[method.Name]); class != "" {
			index.RefineMethodReturnType(model.FQN+"::"+method.Name, class)
		}
		return
	}
	class := source.collectedBy(classNode)
	if class == "" {
		return
	}
	index.AddVirtualMember(model.FQN, &symbols.Symbol{
		Name:       modelCollectionFactory,
		FQN:        model.FQN + "::" + modelCollectionFactory,
		Kind:       symbols.KindMethod,
		URI:        model.URI,
		Visibility: symbols.VisibilityPublic,
		ReturnType: types.Share(class),
		Params:     []symbols.ParamInfo{{Name: "$models", Type: types.Share("array"), DefaultValue: "[]"}},
		Flags:      symbols.FlagVirtual | symbols.FlagOwnClassOnly,
		// Laravel reads #[CollectedBy] off static::class only, so a subclass
		// gets Eloquent's own collection unless it says otherwise.
		DocComment: "Collection from #[CollectedBy]",
	})
}

func (m modelSource) collectedBy(classNode *parser.ClassNode) string {
	for _, attr := range classNode.Attributes {
		if !token.EqualFold(m.resolve(attr.Name), frameworklaravel.CollectedByAttribute) {
			continue
		}
		value, _ := attr.Args.Get("collectionClass", 0)
		if class, ok := strings.CutSuffix(value, "::class"); ok && class != "" {
			return m.resolve(class)
		}
	}
	return ""
}

func (m modelSource) newedClass(decl *ast.Method) string {
	if decl == nil || decl.Body == nil {
		return ""
	}
	class := ""
	ast.Walk(decl.Body, func(n ast.Node) bool {
		if class != "" {
			return false
		}
		ret, ok := n.(*ast.Return)
		if !ok {
			return true
		}
		if created, isNew := ret.Value.(*ast.New); isNew {
			if name, named := created.Class.(*ast.ConstFetch); named && name.Name != nil {
				switch written := m.text(name.Name); token.FoldName(written) {
				case "static", "self", "parent":
				default:
					class = m.resolve(written)
				}
			}
		}
		return false
	})
	return class
}

func hasDocReturn(method parser.MethodNode) bool {
	if method.DocComment == "" {
		return false
	}
	doc := parser.ParseDocBlock(method.DocComment)
	return doc.Return.Type != ""
}

func legacyAccessorName(method string) (string, bool) {
	name, ok := strings.CutPrefix(method, "get")
	if !ok {
		return "", false
	}
	name, ok = strings.CutSuffix(name, "Attribute")
	if !ok || name == "" || name[0] < 'A' || name[0] > 'Z' {
		return "", false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			return "", false
		}
	}
	return name, true
}

func injectRelation(index *symbols.Index, model *symbols.Symbol, methodName string, methodRange textpos.Range, relation modelRelationMethod) {
	propType := "mixed"
	if relation.target != "" {
		if frameworklaravel.IsSingularRelationType(relation.kind) {
			propType = "?" + relation.target
		} else {
			propType = frameworklaravel.EloquentCollection + "<int, " + relation.target + ">"
		}
	}
	propName := "$" + methodName
	addModelProperty(index, model, &symbols.Symbol{
		Name:       propName,
		FQN:        model.FQN + "::" + propName,
		Kind:       symbols.KindProperty,
		URI:        model.URI,
		Visibility: symbols.VisibilityPublic,
		Type:       types.Share(propType),
		Flags:      symbols.FlagVirtual,
		DocComment: relation.kind + frameworklaravel.RelationDocSuffix,
		Range:      methodRange,
	})
}

// methodNameRange is where the index puts the method's own symbol. A
// property made from a method (a relation, an accessor) points there, so go
// to definition on $user->posts opens posts() instead of the top of the file.
func methodNameRange(m parser.MethodNode) textpos.Range {
	return textpos.Range{
		Start: textpos.Position{Line: m.StartLine, Character: m.StartCol},
		End:   textpos.Position{Line: m.StartLine, Character: m.StartCol + len(m.Name)},
	}
}

// resolveWithUses resolves a type name using the file's use statements.
func resolveWithUses(name, ns string, uses []parser.UseNode) string {
	if name == "" {
		return ""
	}
	if strings.HasPrefix(name, "?") {
		return "?" + resolveWithUses(name[1:], ns, uses)
	}
	if symbols.IsPHPBuiltinType(token.FoldName(name)) {
		return name
	}
	return parser.ResolveImportedName(name, ns, uses, "class")
}

// shortClassName extracts the short class name from a potentially qualified name.
func shortClassName(name string) string {
	if i := strings.LastIndex(name, "\\"); i >= 0 {
		return name[i+1:]
	}
	return name
}

func ucFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
