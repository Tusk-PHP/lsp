package document

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/Tusk-PHP/lsp/internal/textpos"
)

type Snapshot struct {
	URI      string
	Version  int
	Text     string
	exact    string
	revision uint64
	diverged bool
}

func newSnapshot(uri string, version int, exact string) Snapshot {
	doc := Snapshot{URI: uri, Version: version}
	doc.setText(exact)
	return doc
}

func (d *Snapshot) setText(exact string) {
	d.exact, d.Text = exact, textpos.CoreText(exact)
}

// LineEnding is the line ending of the text as the editor has it, which Text
// no longer tells when it is a lone \r.
func (d Snapshot) LineEnding() string {
	return textpos.LineEnding(d.exact)
}

func (d Snapshot) Diverged() bool {
	return d.diverged
}

var ErrDiverged = errors.New("the document's text diverged from the editor's; waiting for its full text")

var ErrNotOpen = errors.New("the document is not open")

type Store struct {
	mu       sync.RWMutex
	docs     map[string]Snapshot
	unsaved  map[string]bool
	saved    map[string]string // URI → its text at the last save since it was opened
	revision uint64
}

func NewStore() *Store {
	return &Store{docs: make(map[string]Snapshot), unsaved: make(map[string]bool), saved: make(map[string]string)}
}

func (s *Store) Open(uri string, version int, text string, unsaved bool) Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.unsaved[uri] = unsaved
	delete(s.saved, uri)
	return s.putLocked(newSnapshot(uri, version, text))
}

func (s *Store) Change(uri string, version int, enc Encoding, changes []Change) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, ok := s.docs[uri]
	if !ok {
		return Snapshot{}, fmt.Errorf("change to %s, version %d: %w", uri, version, ErrNotOpen)
	}
	if current.diverged && lastFullText(changes) < 0 {
		return Snapshot{}, fmt.Errorf("change to %s, version %d: %w", uri, version, ErrDiverged)
	}
	text, err := Apply(current.exact, enc, changes)
	if err != nil {
		current.diverged = true
		s.putLocked(current)
		return Snapshot{}, fmt.Errorf("change to %s, version %d: %w", uri, version, err)
	}
	s.unsaved[uri] = true
	return s.putLocked(newSnapshot(uri, version, text)), nil
}

func (s *Store) ShowDiverged(uri, text string) (Snapshot, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, open := s.docs[uri]
	if !open || !doc.diverged {
		return Snapshot{}, false
	}
	doc.setText(text)
	return s.putLocked(doc), true
}

func (s *Store) MarkSaved(uri string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.markSavedLocked(uri)
}

// Saved is the text the open document at uri had when it was last saved,
// whatever was typed since; none when it wasn't saved since it was opened.
func (s *Store) Saved(uri string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	text, ok := s.saved[uri]
	return text, ok
}

func (s *Store) Save(uri, text string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, open := s.docs[uri]
	if open && doc.exact != text {
		doc.setText(text)
		s.putLocked(doc)
	}
	return s.markSavedLocked(uri)
}

func (s *Store) Current(doc Snapshot) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	latest, open := s.docs[doc.URI]
	return open && latest.revision == doc.revision
}

func (s *Store) markSavedLocked(uri string) bool {
	doc, open := s.docs[uri]
	if !open {
		return false
	}
	s.unsaved[uri] = false
	s.saved[uri] = doc.Text
	return true
}

func (s *Store) Close(uri string) (unsaved bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	unsaved = s.unsaved[uri]
	delete(s.unsaved, uri)
	delete(s.saved, uri)
	delete(s.docs, uri)
	return unsaved
}

func (s *Store) Get(uri string) (Snapshot, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	doc, ok := s.docs[uri]
	return doc, ok
}

func (s *Store) Text(uri string) (string, bool) {
	doc, ok := s.Get(uri)
	return doc.Text, ok
}

func (s *Store) All() []Snapshot {
	s.mu.RLock()
	all := make([]Snapshot, 0, len(s.docs))
	for _, doc := range s.docs {
		all = append(all, doc)
	}
	s.mu.RUnlock()
	slices.SortFunc(all, func(a, b Snapshot) int { return strings.Compare(a.URI, b.URI) })
	return all
}

func (s *Store) putLocked(doc Snapshot) Snapshot {
	s.revision++
	doc.revision = s.revision
	s.docs[doc.URI] = doc
	return doc
}
