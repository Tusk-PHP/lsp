package lsp

import (
	"context"
	"sync"
	"time"

	"github.com/Tusk-PHP/lsp/internal/document"
)

// defaultDiagnosticsDelay is how long diagnostics wait after the last edit
// of a document. Typing resets the wait, so a burst of keystrokes is
// analyzed once, after it ends.
const defaultDiagnosticsDelay = 200 * time.Millisecond

// diagDebouncer holds one pending diagnostics run per open document. The
// analysis grows with the size of the file, so it never runs on the message
// loop: a keystroke must not hold up the completion, hover or signature-help
// request queued behind it.
type diagDebouncer struct {
	mu     sync.Mutex
	timers map[string]*time.Timer // URI → pending run
	edited map[string]time.Time   // URI → last edit, for a client that pulls (see settle)
	delay  time.Duration          // zero means defaultDiagnosticsDelay
}

// scheduleDiagnostics publishes diagnostics for uri in the background once
// it has gone unedited for the debounce delay. The run analyzes whatever
// text the document has by then, and publishDiagnostics drops the result if
// the document changed again while it was being worked out. A client that
// pulls asks for them itself, and its pull waits for the delay instead.
func (s *Server) scheduleDiagnostics(uri string) {
	d := &s.diagDebounce
	d.mu.Lock()
	defer d.mu.Unlock()
	if s.clientPullsDiagnostics {
		if d.edited == nil {
			d.edited = make(map[string]time.Time)
		}
		d.edited[uri] = time.Now()
		return
	}
	if t := d.timers[uri]; t != nil {
		t.Stop()
	}
	if d.timers == nil {
		d.timers = make(map[string]*time.Timer)
	}
	var t *time.Timer
	t = time.AfterFunc(d.wait(), func() {
		d.mu.Lock()
		if d.timers[uri] != t {
			// Rescheduled or cancelled after this timer fired.
			d.mu.Unlock()
			return
		}
		delete(d.timers, uri)
		d.mu.Unlock()
		if doc, open := s.docs.Get(uri); open {
			s.publishDiagnosticsInBackground(doc)
		}
	})
	d.timers[uri] = t
}

// wait is how long a diagnostics run waits for the next edit.
func (d *diagDebouncer) wait() time.Duration {
	if d.delay <= 0 {
		return defaultDiagnosticsDelay
	}
	return d.delay
}

// settle waits until uri has gone unedited for the delay, or ctx is done.
func (d *diagDebouncer) settle(ctx context.Context, uri string) {
	for ctx.Err() == nil {
		d.mu.Lock()
		left := time.Until(d.edited[uri].Add(d.wait()))
		d.mu.Unlock()
		if left <= 0 {
			return
		}
		select {
		case <-time.After(left):
		case <-ctx.Done():
		}
	}
}

// publishDiagnosticsInBackground analyzes doc off the message loop as soon
// as one of the diagSlots is free, so opening many documents at once, as a
// restored session does, analyzes no more of them at a time than there are
// processors. A snapshot that is no longer current by the time it gets a slot
// is skipped, and publishDiagnostics drops the result if the document changed
// or closed during the pass, so an edit that arrives first wins.
func (s *Server) publishDiagnosticsInBackground(doc document.Snapshot) {
	if s.clientPullsDiagnostics {
		s.refreshDiagnostics()
		return
	}
	s.goSafe("diagnostics:"+doc.URI, func() {
		s.diagSlots <- struct{}{}
		defer func() { <-s.diagSlots }()
		if !s.docs.Current(doc) {
			return
		}
		s.publishDiagnostics(doc)
	})
}

// cancelDiagnostics drops the pending diagnostics run of uri, if any.
func (s *Server) cancelDiagnostics(uri string) {
	d := &s.diagDebounce
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.edited, uri)
	if t := d.timers[uri]; t != nil {
		t.Stop()
		delete(d.timers, uri)
	}
}

// cancelAllDiagnostics drops every pending diagnostics run.
func (s *Server) cancelAllDiagnostics() {
	d := &s.diagDebounce
	d.mu.Lock()
	defer d.mu.Unlock()
	for uri, t := range d.timers {
		t.Stop()
		delete(d.timers, uri)
	}
}
