package resolve

import (
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

// paramDocType is a parameter's PHPDoc type: a `@var` in its own doc comment
// (PHP 8.6), else the function's `@param` for it.
func paramDocType(param parser.ParamNode, fnDoc *parser.DocBlock, varName string) string {
	if param.DocComment != "" {
		for _, v := range parser.ParseDocBlock(param.DocComment).Vars {
			if v.Type != "" && (v.Name == "" || v.Name == varName) {
				return v.Type
			}
		}
	}
	return resolveDocParam(fnDoc, varName)
}

func resolveDocParam(doc *parser.DocBlock, varName string) string {
	for _, param := range doc.Params {
		if param.Name == varName {
			return param.Type
		}
	}
	return ""
}

func (r *Resolver) resolveMethodParamTypeTyped(method *parser.MethodNode, varName string, file *parser.FileNode) ResolvedType {
	for _, param := range method.Params {
		if param.Name != varName {
			continue
		}
		if docType := paramDocType(param, parser.ParseDocBlock(method.DocComment), varName); docType != "" {
			docType = r.expandTypeAliases(docType, FindEnclosingClass(file, textpos.Position{Line: method.StartLine}), file)
			if rt := r.resolveDocType(docType, file); !rt.IsEmpty() {
				return rt
			}
		}
		return r.resolveDocType(paramTypeName(param), file)
	}
	return ResolvedType{}
}

func (r *Resolver) resolveFunctionParamTypeTyped(fn *parser.FunctionNode, varName string, file *parser.FileNode) ResolvedType {
	for _, param := range fn.Params {
		if param.Name != varName {
			continue
		}
		if docType := paramDocType(param, parser.ParseDocBlock(fn.DocComment), varName); docType != "" {
			if rt := r.resolveDocType(docType, file); !rt.IsEmpty() {
				return rt
			}
		}
		return r.resolveDocType(paramTypeName(param), file)
	}
	return ResolvedType{}
}

func (r *Resolver) resolveMethodParamType(method *parser.MethodNode, varName string, file *parser.FileNode) string {
	if rt := r.resolveMethodParamTypeTyped(method, varName, file); !rt.IsEmpty() {
		return rt.BaseFQN()
	}
	return ""
}

func (r *Resolver) resolveFunctionParamType(fn *parser.FunctionNode, varName string, file *parser.FileNode) string {
	if rt := r.resolveFunctionParamTypeTyped(fn, varName, file); !rt.IsEmpty() {
		return rt.BaseFQN()
	}
	return ""
}

// ParamDocSummary returns the summary of the doc comment written on the
// parameter varName (PHP 8.6) of the method or function enclosing pos, or ""
// when it has none.
func ParamDocSummary(file *parser.FileNode, pos textpos.Position, varName string) string {
	if file == nil {
		return ""
	}
	var params []parser.ParamNode
	if m := FindEnclosingMethod(file, pos); m != nil {
		params = m.Params
	}
	for _, fn := range file.Functions {
		if pos.Line >= fn.StartLine && (fn.EndLine == 0 || pos.Line <= fn.EndLine) {
			params = append(params, fn.Params...)
		}
	}
	for _, p := range params {
		if p.Name != varName || p.DocComment == "" {
			continue
		}
		if doc := parser.ParseDocBlock(p.DocComment); doc.Summary != "" {
			return doc.Summary
		}
	}
	return ""
}

// paramTypeName returns a parameter's declared type, or else the class its
// PHP 8.1 `= new Foo()` default creates.
func paramTypeName(param parser.ParamNode) string {
	if param.Type.Name != "" {
		return param.Type.Name
	}
	rest, ok := cutKeyword(param.DefaultValue, "new")
	if !ok {
		return ""
	}
	if open := strings.IndexByte(rest, '('); open >= 0 {
		rest = rest[:open]
	}
	return strings.TrimSpace(rest)
}
