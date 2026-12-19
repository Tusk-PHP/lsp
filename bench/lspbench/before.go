package main

// before.go — what a case does to the workspace right before it is asked: a
// burst of typing in its file, or a file written on disk while the server runs.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"
	"unicode/utf8"
)

// prepare writes c.Before's file, if it has one, and returns what puts it back.
// Typing is replayed before each call instead, by beforeCall.
func (s *session) prepare(c Case) (undo func(), err error) {
	if c.Before == nil || c.Before.WriteFile == nil {
		return func() {}, nil
	}
	return s.writeFile(c.Before.WriteFile)
}

// beforeCall replays c.Before's typing burst, so every warm-up and timed call
// of the case is asked right after it, with the edits possibly still being
// processed. It records the burst's size in res.Meta.
func (s *session) beforeCall(c Case, res *CaseResult) error {
	if c.Before == nil || c.Before.Typing == nil {
		return nil
	}
	n, err := s.typeBurst(c.File, c.Before.Typing)
	res.Meta["edits"] = n
	return err
}

// incrementalSync reports whether the server asked for ranged didChange edits
// (TextDocumentSyncKind 2) rather than the whole text.
func (s *session) incrementalSync() bool {
	switch v := s.caps["textDocumentSync"].(type) {
	case float64:
		return v == 2
	case map[string]interface{}:
		change, _ := v["change"].(float64)
		return change == 2
	}
	return false
}

// typeBurst types t.Text at its caret in rel one character at a time, then
// deletes it the same way, t.Rounds times, and returns how many didChange
// notifications it sent. The document ends as it started.
func (s *session) typeBurst(rel string, t *Typing) (int, error) {
	if err := s.didOpen(rel); err != nil {
		return 0, err
	}
	src, err := s.source(rel)
	if err != nil {
		return 0, err
	}
	at, err := caretOffset(src, Case{ID: "before.typing", Anchor: t.Anchor, Occurrence: t.Occurrence, Offset: t.Offset})
	if err != nil {
		return 0, err
	}
	uri := s.uri(rel)
	edits := burstEdits(src, at, t.Text, max(t.Rounds, 1), s.incrementalSync())
	for i, edit := range edits {
		s.versions[uri]++
		if err := s.client.Notify("textDocument/didChange", map[string]interface{}{
			"textDocument":   map[string]interface{}{"uri": uri, "version": s.versions[uri]},
			"contentChanges": []interface{}{edit},
		}); err != nil {
			return i, err
		}
	}
	return len(edits), nil
}

// burstEdits is the didChange content change of each keystroke when text is
// typed at byte offset at of src one character at a time and then deleted the
// same way, rounds times: a ranged edit when incremental, the whole text
// otherwise.
func burstEdits(src string, at int, text string, rounds int, incremental bool) []map[string]interface{} {
	head, tail := src[:at], src[at:]
	var edits []map[string]interface{}
	// change replaces typed[from:to] with ins, where typed is what has been
	// typed at the caret so far.
	change := func(typed string, from, to int, ins string) {
		if !incremental {
			edits = append(edits, map[string]interface{}{"text": head + typed[:from] + ins + typed[to:] + tail})
			return
		}
		start := byteOffsetToPosition(head+typed[:from], len(head)+from)
		end := byteOffsetToPosition(head+typed[:to], len(head)+to)
		edits = append(edits, map[string]interface{}{"range": map[string]interface{}{"start": start, "end": end}, "text": ins})
	}
	for round := 0; round < rounds; round++ {
		typed := ""
		for _, r := range text {
			change(typed, len(typed), len(typed), string(r))
			typed += string(r)
		}
		for typed != "" {
			_, size := utf8.DecodeLastRuneInString(typed)
			change(typed, len(typed)-size, len(typed), "")
			typed = typed[:len(typed)-size]
		}
	}
	return edits
}

// writeFile writes w under the root and reports it to the server, and returns
// what puts the file back as it was and reports that too.
func (s *session) writeFile(w *DiskWrite) (func(), error) {
	if !filepath.IsLocal(w.Path) {
		return func() {}, fmt.Errorf("before.writeFile: %q is not a path inside the workspace", w.Path)
	}
	path := filepath.Join(s.root, w.Path)
	old, readErr := os.ReadFile(path)
	existed := readErr == nil
	if err := os.WriteFile(path, []byte(w.Text), 0o644); err != nil {
		return func() {}, err
	}
	delete(s.srcCache, w.Path)
	uri := pathToURI(path)
	created, changed, deleted := 1, 2, 3
	if existed {
		s.notifyWatched(uri, changed)
	} else {
		s.notifyWatched(uri, created)
	}
	return func() {
		delete(s.srcCache, w.Path)
		if existed {
			if err := os.WriteFile(path, old, 0o644); err != nil {
				fmt.Fprintf(os.Stderr, "lspbench: restoring %s: %v\n", path, err)
			}
			s.notifyWatched(uri, changed)
			return
		}
		if err := os.Remove(path); err != nil {
			fmt.Fprintf(os.Stderr, "lspbench: removing %s: %v\n", path, err)
		}
		s.notifyWatched(uri, deleted)
	}, nil
}

func (s *session) notifyWatched(uri string, kind int) {
	_ = s.client.Notify("workspace/didChangeWatchedFiles", map[string]interface{}{
		"changes": []interface{}{map[string]interface{}{"uri": uri, "type": kind}},
	})
}

// awaitPass asks a case until its answer passes, after a file was written on
// disk, and records how long that took as settleMs. It reports false, with the
// case graded on its last answer, when the timeout passes first.
func (s *session) awaitPass(c Case, method string, params map[string]interface{}, src string, pos Position, res *CaseResult) bool {
	timeout := time.Duration(c.Before.WriteFile.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	start := time.Now()
	for {
		ctx, cancel := context.WithTimeout(context.Background(), s.timeout)
		raw, err := s.client.Call(ctx, method, params)
		cancel()
		probe := CaseResult{Meta: map[string]interface{}{}}
		if err == nil {
			s.grade(c, raw, &probe, src, pos)
		}
		if probe.Status == StatusPass {
			res.Meta["settleMs"] = msSince(start)
			return true
		}
		if time.Since(start) > timeout {
			res.Status, res.Detail = StatusFail, fmt.Sprintf("no right answer %s after the file was written: %s", timeout, probe.Detail)
			if err != nil {
				res.Detail = err.Error()
			}
			return false
		}
		time.Sleep(50 * time.Millisecond)
	}
}
