package symbols

import (
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/lsp/internal/types"
	"github.com/Tusk-PHP/parser/token"
)

func fileDeclarations(uri string, file *parser.FileNode) []*Symbol {
	decls := make([]*Symbol, 0, len(file.Classes)+len(file.AnonymousClasses)+len(file.Interfaces)+
		len(file.Traits)+len(file.Enums)+len(file.Constants)+len(file.Defines)+len(file.Functions))
	for i := range file.Classes {
		decls = append(decls, classSymbol(uri, &file.Classes[i]))
	}
	for i := range file.AnonymousClasses {
		decls = append(decls, classSymbol(uri, &file.AnonymousClasses[i]))
	}
	for i := range file.Interfaces {
		decls = append(decls, interfaceSymbol(uri, &file.Interfaces[i]))
	}
	for i := range file.Traits {
		decls = append(decls, traitSymbol(uri, &file.Traits[i]))
	}
	for i := range file.Enums {
		decls = append(decls, enumSymbol(uri, &file.Enums[i]))
	}
	decls = appendGlobalConstants(decls, uri, file.Constants)
	decls = appendGlobalConstants(decls, uri, file.Defines)
	for i := range file.Functions {
		decls = append(decls, FunctionSymbol(uri, &file.Functions[i]))
	}
	return decls
}

func classSymbol(uri string, c *parser.ClassNode) *Symbol {
	fqn := c.FullName
	resolve, uses := namespaceResolver(c.Namespace), c.Namespace.Uses
	sym := &Symbol{Name: c.Name, FQN: fqn, Kind: KindClass, URI: uri, DocComment: qualifyDocTypes(c.DocComment, uses),
		Flags: FlagIf(FlagAbstract, c.IsAbstract) | FlagIf(FlagFinal, c.IsFinal) | FlagIf(FlagReadonly, c.IsReadonly) | FlagIf(FlagConditional, c.Conditional),
		more: moreOf(symbolMore{Implements: resolveNames(c.Implements, resolve), Traits: resolveNames(c.Traits, resolve), traitRules: newTraitRules(fqn, c.TraitRules, resolve),
			Attributes: indexAttributes(c.Attributes, resolve)}),
		Range: symRange(c.StartLine, c.StartCol, len(c.Name))}
	if c.Extends != "" {
		sym.SetExtends(resolve(c.Extends))
	}
	addProperties(uri, sym, c.Properties, resolve, uses)
	addMethods(uri, sym, c.Methods, resolve, uses)
	addClassConstants(uri, sym, c.Constants, resolve, uses)
	addVirtualMembers(uri, sym, c.DocMembers, resolve)
	sym.SetSupertypes(append(sym.Supertypes(), traitUseSupertypes(c.TraitUseDoc, uses, resolve)...))
	return sym
}

func interfaceSymbol(uri string, iface *parser.InterfaceNode) *Symbol {
	resolve, uses := namespaceResolver(iface.Namespace), iface.Namespace.Uses
	sym := &Symbol{Name: iface.Name, FQN: iface.FullName, Kind: KindInterface, URI: uri, DocComment: qualifyDocTypes(iface.DocComment, uses),
		more:  moreOf(symbolMore{Implements: resolveNames(iface.Extends, resolve), Attributes: indexAttributes(iface.Attributes, resolve)}),
		Range: symRange(iface.StartLine, iface.StartCol, len(iface.Name))}
	addProperties(uri, sym, iface.Properties, resolve, uses)
	addMethods(uri, sym, iface.Methods, resolve, uses)
	addClassConstants(uri, sym, iface.Constants, resolve, uses)
	addVirtualMembers(uri, sym, iface.DocMembers, resolve)
	return sym
}

func traitSymbol(uri string, tr *parser.TraitNode) *Symbol {
	fqn := tr.FullName
	resolve, uses := namespaceResolver(tr.Namespace), tr.Namespace.Uses
	sym := &Symbol{Name: tr.Name, FQN: fqn, Kind: KindTrait, URI: uri, DocComment: qualifyDocTypes(tr.DocComment, uses),
		more:  moreOf(symbolMore{Traits: resolveNames(tr.Traits, resolve), traitRules: newTraitRules(fqn, tr.TraitRules, resolve)}),
		Range: symRange(tr.StartLine, tr.StartCol, len(tr.Name))}
	addProperties(uri, sym, tr.Properties, resolve, uses)
	addMethods(uri, sym, tr.Methods, resolve, uses)
	addClassConstants(uri, sym, tr.Constants, resolve, uses)
	addVirtualMembers(uri, sym, tr.DocMembers, resolve)
	sym.SetSupertypes(append(sym.Supertypes(), traitUseSupertypes(tr.TraitUseDoc, uses, resolve)...))
	return sym
}

func enumSymbol(uri string, en *parser.EnumNode) *Symbol {
	fqn := en.FullName
	resolve, uses := namespaceResolver(en.Namespace), en.Namespace.Uses
	sym := &Symbol{Name: en.Name, FQN: fqn, Kind: KindEnum, URI: uri, DocComment: qualifyDocTypes(en.DocComment, uses),
		more: moreOf(symbolMore{BackedType: en.BackedType, Implements: enumInterfaces(resolveNames(en.Implements, resolve), en.BackedType != ""), Traits: resolveNames(en.Traits, resolve),
			traitRules: newTraitRules(fqn, en.TraitRules, resolve),
			Attributes: indexAttributes(en.Attributes, resolve)}),
		Range: symRange(en.StartLine, en.StartCol, len(en.Name))}
	for _, ec := range en.Cases {
		sym.Children = append(sym.Children, &Symbol{Name: ec.Name, FQN: fqn + "::" + ec.Name, Kind: KindEnumCase, URI: uri, ParentFQN: fqn,
			more:       moreOf(symbolMore{Value: ec.Value, Attributes: indexAttributes(ec.Attributes, resolve)}),
			DocComment: ec.DocComment,
			Range:      symRange(ec.StartLine, ec.StartCol, len(ec.Name))})
	}
	addProperties(uri, sym, en.Properties, resolve, uses)
	addMethods(uri, sym, en.Methods, resolve, uses)
	addClassConstants(uri, sym, en.Constants, resolve, uses)
	addEnumMembers(uri, sym)
	return sym
}

// FunctionSymbol is the symbol the index keeps for a function declared in
// file, with its names resolved against that file's namespace and imports.
func FunctionSymbol(uri string, fn *parser.FunctionNode) *Symbol {
	resolve := namespaceResolver(fn.Namespace)
	sym := &Symbol{Name: fn.Name, FQN: fn.FullName, Kind: KindFunction, URI: uri, ReturnType: types.Share(resolve(fn.ReturnType.Name)), Flags: FlagIf(FlagReturnsByRef, fn.ByRef),
		DocComment: qualifyDocTypes(fn.DocComment, fn.Namespace.Uses), Range: symRange(fn.StartLine, fn.StartCol, len(fn.Name))}
	sym.more = moreOf(symbolMore{Attributes: indexAttributes(fn.Attributes, resolve), Templates: docTemplates(sym.DocComment, resolve), Forward: paramForward(fn.Forward, resolve, fn.Namespace.Uses)})
	sym.Params = paramInfos(fn.Params, resolve)
	return sym
}

func paramInfos(params []parser.ParamNode, resolve func(string) string) []ParamInfo {
	if len(params) == 0 {
		return nil
	}
	out := make([]ParamInfo, len(params))
	for i, p := range params {
		out[i] = ParamInfo{Name: p.Name, Type: types.Share(resolve(p.Type.Name)), DefaultValue: p.DefaultValue, DefaultType: p.DefaultType, IsVariadic: p.IsVariadic, IsReference: p.IsReference}
	}
	return out
}

// paramForward is f with the names it's written with resolved: its classes,
// and a function that is imported or qualified, which then starts with `\`.
func paramForward(f *parser.ParamForward, resolve func(string) string, uses []parser.UseNode) *parser.ParamForward {
	if f == nil {
		return nil
	}
	out := *f
	out.Steps = slices.Clone(out.Steps)
	if out.DefaultClass {
		out.Default = resolve(out.Default)
	}
	switch out.Class {
	case "$this":
		return &out
	case "":
	default:
		out.Class = resolve(out.Class)
		return &out
	}
	name := out.Steps[0].Name
	if strings.Contains(name, `\`) {
		name = `\` + strings.TrimPrefix(resolve(name), `\`)
	}
	for _, u := range uses {
		if u.Kind == "function" && token.EqualFold(u.Alias, name) {
			name = `\` + u.FullName
		}
	}
	out.Steps[0].Name = name
	return &out
}

func addMethods(uri string, parent *Symbol, methods []parser.MethodNode, resolve func(string) string, uses []parser.UseNode) {
	for _, m := range methods {
		ms := &Symbol{
			Name:       m.Name,
			FQN:        parent.FQN + "::" + m.Name,
			Kind:       KindMethod,
			URI:        uri,
			Visibility: VisibilityOf(m.Visibility),
			Flags:      FlagIf(FlagStatic, m.IsStatic) | FlagIf(FlagAbstract, m.IsAbstract) | FlagIf(FlagFinal, m.IsFinal) | FlagIf(FlagReturnsByRef, m.ByRef),
			ReturnType: types.Share(resolve(m.ReturnType.Name)),
			DocComment: qualifyDocTypes(m.DocComment, uses),
			ParentFQN:  parent.FQN,
			Range:      symRange(m.StartLine, m.StartCol, len(m.Name)),
		}
		ms.more = moreOf(symbolMore{Attributes: indexAttributes(m.Attributes, resolve), Templates: docTemplates(ms.DocComment, resolve), Forward: paramForward(m.Forward, resolve, uses)})
		ms.Params = paramInfos(m.Params, resolve)
		parent.Children = append(parent.Children, ms)
	}
}

func addProperties(uri string, parent *Symbol, props []parser.PropertyNode, resolve func(string) string, uses []parser.UseNode) {
	for _, prop := range props {
		parent.Children = append(parent.Children, &Symbol{Name: prop.Name, FQN: parent.FQN + "::" + prop.Name, Kind: KindProperty, URI: uri,
			Visibility: VisibilityOf(prop.Visibility), SetVisibility: VisibilityOf(prop.SetVisibility),
			Flags: FlagIf(FlagStatic, prop.IsStatic) | FlagIf(FlagReadonly, prop.IsReadonly), Type: types.Share(resolve(prop.Type.Name)),
			DocComment: qualifyDocTypes(prop.DocComment, uses), ParentFQN: parent.FQN,
			more: moreOf(symbolMore{Value: prop.DefaultValue, Attributes: indexAttributes(prop.Attributes, resolve),
				Hooks: append([]parser.PropertyHook(nil), prop.Hooks...)}),
			Range: symRange(prop.StartLine, prop.StartCol, len(prop.Name))})
	}
}

// addEnumMembers adds what PHP gives every enum: `name` and `cases()`, and for
// backed enums `value`, `from()` and `tryFrom()`. They point at the enum itself.
func addEnumMembers(uri string, enum *Symbol) {
	add := func(member *Symbol) {
		member.FQN = enum.FQN + "::" + member.Name
		member.URI = uri
		member.ParentFQN = enum.FQN
		member.Visibility = VisibilityPublic
		member.Range = enum.Range
		enum.Children = append(enum.Children, member)
	}
	add(&Symbol{Name: "$name", Kind: KindProperty, Type: types.Share("string"), Flags: FlagReadonly})
	add(&Symbol{Name: "cases", Kind: KindMethod, Flags: FlagStatic, ReturnType: types.Share("array"),
		DocComment: "/** @return " + enum.FQN + "[] */"})
	if enum.BackedType() == "" {
		return
	}
	value := []ParamInfo{{Name: "$value", Type: types.Share("int|string")}}
	add(&Symbol{Name: "$value", Kind: KindProperty, Type: types.Share(enum.BackedType()), Flags: FlagReadonly})
	add(&Symbol{Name: "from", Kind: KindMethod, Flags: FlagStatic, ReturnType: types.Share(enum.FQN), Params: value})
	add(&Symbol{Name: "tryFrom", Kind: KindMethod, Flags: FlagStatic, ReturnType: types.Share("?" + enum.FQN), Params: value})
}

// addVirtualMembers parses @property/@method docblock tags on a class-level
// symbol and injects them as virtual children so they appear in completion/hover.
// written says where the file has the tags: the symbol's own comment is longer
// than the file's where it names imported classes in full.
func addVirtualMembers(uri string, parent *Symbol, written []parser.DocMember, resolve func(string) string) {
	doc := parser.ParseDocBlock(parent.DocComment)
	fqn := parent.FQN

	indexTypeAliases(parent, doc, resolve)
	parent.SetTemplates(templateParams(doc, resolve))
	parent.SetSupertypes(supertypes(doc, resolve))
	templates := templateNames(parent.Templates())

	for _, prop := range doc.Properties {
		if prop.Name == "" {
			continue
		}
		propName := "$" + prop.Name
		parent.Children = append(parent.Children, &Symbol{
			Name:       propName,
			FQN:        fqn + "::" + propName,
			Kind:       KindProperty,
			URI:        uri,
			Visibility: VisibilityPublic,
			Type:       types.Share(resolveDocTypeString(prop.Type, resolve, templates)),
			ParentFQN:  fqn,
			Flags:      FlagVirtual,
			DocComment: prop.Description,
			Range:      docMemberRange(written, propName),
		})
	}

	for _, method := range doc.Methods {
		parent.Children = append(parent.Children, docMethodSymbol(fqn, uri, method, written, resolve, templates))
	}
}

// docMemberRange is where the first tag that declares the member name has it.
func docMemberRange(written []parser.DocMember, name string) textpos.Range {
	for _, m := range written {
		if m.Name == name {
			return symRange(m.Line, m.Col, len(name))
		}
	}
	return textpos.Range{}
}
