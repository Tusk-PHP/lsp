// Package inlayhint implements the textDocument/inlayHint LSP request handler.
// It provides five categories of inline type and parameter-name annotations for
// PHP source files: variable type hints, foreach variable types, closure return
// types, method return types, and call-site parameter name labels.
package inlayhint

import (
	"cmp"
	"math"
	"slices"

	"github.com/Tusk-PHP/lsp/internal/container"

	"github.com/Tusk-PHP/lsp/internal/config"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
)

// Provider produces inlay hints for a PHP source file.
// It is designed to be constructed once and reused across requests.
type Provider struct {
	index  *symbols.Index
	engine *resolve.Engine
}

// NewProvider creates a Provider backed by the shared symbol index, typing
// container calls through ca when it is set.
func NewProvider(index *symbols.Index, ca *container.ContainerAnalyzer) *Provider {
	return &Provider{index: index, engine: container.NewEngine(index, ca)}
}

// GetInlayHints returns all inlay hints for the given source file, filtered by
// the configuration flags.  The returned slice is sorted by line then character
// for deterministic output.
func (p *Provider) GetInlayHints(uri, source string, cfg *config.InlayHintsConfig) []protocol.InlayHint {
	return p.GetInlayHintsIn(uri, source, protocol.Range{End: protocol.Position{Line: math.MaxInt}}, cfg)
}

// GetInlayHintsIn returns the hints of GetInlayHints whose position is in
// within, resolving only the code that can give one there.
func (p *Provider) GetInlayHintsIn(uri, source string, within protocol.Range, cfg *config.InlayHintsConfig) []protocol.InlayHint {
	if !cfg.Enabled {
		return nil
	}

	tree, file := sourcectx.IndexedTree(p.index, uri, source)
	r := p.engine.ResolverFor(uri, source)
	offsets := ast.NewLines(source)
	h := &hinter{
		index:   r.Index,
		r:       r,
		file:    file,
		blocks:  sourcectx.BlocksOf(offsets, file),
		lines:   r.Lines(source),
		offsets: offsets,
		cfg:     cfg,
		within:  within,
		walked:  linesOf(offsets, within, len(source)),
	}
	ast.Walk(tree, h.visit)

	slices.SortStableFunc(h.hints, func(a, b protocol.InlayHint) int { return comparePositions(a.Position, b.Position) })
	return h.hints
}

// linesOf is the span of the lines a range touches.
func linesOf(lines ast.Lines, r protocol.Range, size int) ast.Span {
	start, _ := lines.Offset(r.Start.Line, 0, size)
	end, _ := lines.Offset(min(r.End.Line, len(lines))+1, 0, size)
	return ast.Span{Start: start, End: end}
}

func comparePositions(a, b protocol.Position) int {
	return cmp.Or(cmp.Compare(a.Line, b.Line), cmp.Compare(a.Character, b.Character))
}
