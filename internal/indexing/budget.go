package indexing

import "sync"

// Budget admits project files against the maxIndexFiles limit (0 for no
// limit). A startup walk admits files between Begin and Finish; afterwards it
// only counts them, and a file created or deleted later takes or frees a place.
type Budget struct {
	mu       sync.Mutex
	limit    int
	walked   bool
	admitted map[string]struct{}
	indexed  int
}

// NewBudget returns a budget of limit files.
func NewBudget(limit int) *Budget {
	return &Budget{limit: limit, admitted: map[string]struct{}{}}
}

// Begin starts a new walk, forgetting what an earlier one admitted.
func (p *Budget) Begin() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.walked {
		p.walked = false
		p.admitted = map[string]struct{}{}
	}
}

// Admit admits path during a walk, unless the limit is reached. A path
// already admitted stays admitted.
func (p *Budget) Admit(path string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.admitLocked(path)
}

// AdmitLoaded admits a file a class loader reads before the walk has
// finished, so the walk counts it once; after the walk it admits nothing.
func (p *Budget) AdmitLoaded(path string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.walked && p.admitLocked(path)
}

func (p *Budget) admitLocked(path string) bool {
	if _, ok := p.admitted[path]; ok {
		return true
	}
	if p.limit > 0 && len(p.admitted) >= p.limit {
		return false
	}
	p.admitted[path] = struct{}{}
	return true
}

// Finish ends the walk and returns how many files it admitted.
func (p *Budget) Finish() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	count := len(p.admitted)
	p.walked = true
	p.admitted = nil
	p.indexed = count
	return count
}

// AdmitCreated admits a file that is new to the index, unless the limit is
// reached.
func (p *Budget) AdmitCreated(path string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.walked {
		return p.admitLocked(path)
	}
	if p.limit > 0 && p.indexed >= p.limit {
		return false
	}
	p.indexed++
	return true
}

// Release frees the place of a file that was deleted.
func (p *Budget) Release(path string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.walked {
		delete(p.admitted, path)
		return
	}
	p.indexed--
}

// Rescope sets a new limit after a configuration change, with indexed the
// files the new scope holds.
func (p *Budget) Rescope(limit, indexed int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.limit = limit
	p.walked = true
	p.admitted = nil
	p.indexed = indexed
}
