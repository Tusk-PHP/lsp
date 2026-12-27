package resolve

import (
	"sync"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/types"
)

// parseCacheSize bounds each of the resolver's parse caches. When one fills
// up it starts over, which keeps it to what the current requests touch.
const parseCacheSize = 4096

// parseCache remembers parsed docblocks and written types by their text.
// Resolving a chain reads the same members' PHPDoc again and again; the text
// is the key, so an entry never goes stale and nothing has to invalidate it.
// Results are shared: callers must not modify them.
type parseCache struct {
	mu    sync.Mutex
	docs  map[string]*parser.DocBlock
	types map[string]writtenType
}

// parseDoc is parser.ParseDocBlock, cached. The result is read-only.
func (r *Resolver) parseDoc(raw string) *parser.DocBlock {
	c := &r.parsed
	c.mu.Lock()
	if doc, ok := c.docs[raw]; ok {
		c.mu.Unlock()
		return doc
	}
	c.mu.Unlock()
	doc := parser.ParseDocBlock(raw)
	c.mu.Lock()
	if c.docs == nil || len(c.docs) >= parseCacheSize {
		c.docs = make(map[string]*parser.DocBlock, 256)
	}
	c.docs[raw] = doc
	c.mu.Unlock()
	return doc
}

// writtenType is a type as written, and what it reads as with its names still
// as they were written.
type writtenType struct {
	*types.Shared
	read func() ResolvedType
}

// written is the type written as raw, shared with everyone who has the same
// text (types.Share). The cache holds the types recent requests asked for, so
// that they stay parsed between requests.
func (r *Resolver) written(raw string) writtenType {
	if raw == "" {
		return writtenType{read: func() ResolvedType { return ResolvedType{} }}
	}
	c := &r.parsed
	c.mu.Lock()
	t, ok := c.types[raw]
	c.mu.Unlock()
	if ok {
		return t
	}
	shared := types.Share(raw)
	t = writtenType{Shared: shared, read: sync.OnceValue(func() ResolvedType {
		return TypeOf(shared)
	})}
	c.mu.Lock()
	if c.types == nil || len(c.types) >= parseCacheSize {
		c.types = make(map[string]writtenType, 256)
	}
	c.types[shared.Text()] = t
	c.mu.Unlock()
	return t
}

// parseType is ParseGenericType of a type parsed once. The result is
// read-only: transform it (applyEnv and the like build new types) rather than
// changing it.
func (r *Resolver) parseType(raw string) ResolvedType {
	return r.written(raw).read()
}

// TypeOf reads a type the index holds, with its names as the index has them.
func TypeOf(t *types.Shared) ResolvedType {
	return resolvedTypeFromDocType(*t.Expr())
}

// readShared is parseType of a type the index holds.
func (r *Resolver) readShared(t *types.Shared) ResolvedType {
	return r.parseType(t.Text())
}
