package parser

import (
	"fmt"
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"math/bits"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/php/ast"
)

type importKinds uint8

const (
	classImport importKinds = 1 << iota
	functionImport
	constImport

	foldedImports = classImport | functionImport
)

func importKindOf(kind string) importKinds {
	switch kind {
	case "class":
		return classImport
	case "function":
		return functionImport
	case "const":
		return constImport
	}
	panic(fmt.Sprintf("parser: unknown import kind %q", kind))
}

type ImportReferences struct {
	used map[string]importKinds
	// blocks hold, in a file with several namespace blocks, what each
	// block's code uses of that block's imports.
	blocks []importBlock
	lines  ast.Lines
	size   int
}

type importBlock struct {
	span ast.Span
	used map[string]importKinds
}

type importCollector struct {
	imported map[string]importKinds
	used     map[string]importKinds
	pending  int
}

func (refs ImportReferences) Used(u UseNode) bool {
	used := refs.used
	if len(refs.blocks) > 0 {
		used = nil
		off, _ := refs.lines.Offset(u.StartLine, u.StartCol, refs.size)
		for _, b := range refs.blocks {
			if b.span.Start <= off && off < b.span.End {
				used = b.used
				break
			}
		}
		if used == nil {
			// An import outside every block isn't one this file read:
			// never call it unused.
			return true
		}
	}
	kind := importKindOf(u.Kind)
	var buf [64]byte
	return used[string(appendImportKey(buf[:0], u.Alias, kind))]&kind != 0
}

func appendImportKey(dst []byte, name string, kinds importKinds) []byte {
	if kinds&foldedImports == 0 {
		return append(dst, name...)
	}
	for i := 0; i < len(name); i++ {
		dst = append(dst, token.LowerASCII(name[i]))
	}
	return dst
}

func isAnnotationComment(comment string) bool {
	body, ok := strings.CutPrefix(comment, "/*")
	return ok && strings.HasPrefix(strings.TrimLeft(body, "* \t\r\n"), "@")
}

func (c *importCollector) mark(name string, kinds importKinds) {
	var buf [64]byte
	if exact := kinds &^ foldedImports; exact != 0 {
		c.markKey(appendImportKey(buf[:0], name, exact), exact)
	}
	if folded := kinds & foldedImports; folded != 0 {
		c.markKey(appendImportKey(buf[:0], name, folded), folded)
	}
}

func (c *importCollector) markKey(key []byte, kinds importKinds) {
	hit := c.imported[string(key)] & kinds &^ c.used[string(key)]
	if hit == 0 {
		return
	}
	c.used[string(key)] |= hit
	c.pending -= bits.OnesCount8(uint8(hit))
}
