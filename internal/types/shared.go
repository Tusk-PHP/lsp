package types

import (
	"hash/maphash"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"weak"
)

// Shared is a type as a declaration or a docblock writes it. A project repeats
// the same few thousand types hundreds of thousands of times, so everyone who
// has the same text holds the same Shared: its structure is parsed once, the
// first time it is read, and it goes away with the last one to hold it.
//
// A nil *Shared is no type at all.
type Shared struct {
	text string
	expr atomic.Pointer[TypeExpr]
}

// Text is the type as written.
func (s *Shared) Text() string {
	if s == nil {
		return ""
	}
	return s.text
}

var noType TypeExpr

// Expr is the type's structure. It is read-only: everyone who holds the type
// gets the same one.
func (s *Shared) Expr() *TypeExpr {
	if s == nil {
		return &noType
	}
	if expr := s.expr.Load(); expr != nil {
		return expr
	}
	expr := ParseTypeExpr(s.text)
	if s.expr.CompareAndSwap(nil, &expr) {
		return &expr
	}
	return s.expr.Load()
}

// Share gives the type written as text, or nil for no text.
func Share(text string) *Shared {
	if text == "" {
		return nil
	}
	return shardOf(text).share(text)
}

// shards spread the table over several locks: files are indexed in parallel.
var (
	shards    [64]shard
	shardSeed = maphash.MakeSeed()
)

func shardOf(text string) *shard {
	return &shards[maphash.String(shardSeed, text)%uint64(len(shards))]
}

type shard struct {
	mu    sync.RWMutex
	types map[string]weak.Pointer[Shared]
}

func (t *shard) share(text string) *Shared {
	t.mu.RLock()
	s := t.types[text].Value()
	t.mu.RUnlock()
	if s != nil {
		return s
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if s := t.types[text].Value(); s != nil {
		return s
	}
	// The text may be a piece of a whole file, which it would keep in memory.
	s = &Shared{text: strings.Clone(text)}
	if t.types == nil {
		t.types = make(map[string]weak.Pointer[Shared])
	}
	t.types[s.text] = weak.Make(s)
	runtime.AddCleanup(s, t.forget, s.text)
	return s
}

// forget drops a type nobody holds any more, unless its text has been shared
// again since.
func (t *shard) forget(text string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.types[text].Value() == nil {
		delete(t.types, text)
	}
}
