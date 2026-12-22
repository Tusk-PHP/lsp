package lsp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/textpos"
)

func framed(t *testing.T, msgs ...*jsonRPCMessage) string {
	t.Helper()
	var b strings.Builder
	for _, msg := range msgs {
		body, err := json.Marshal(msg)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&b, "Content-Length: %d\r\n\r\n%s", len(body), body)
	}
	return b.String()
}

func indexedText(s *Server, uri string) string {
	return s.mainFolder().index().GetFileSource(uri)
}

// While more messages are waiting, an edit holds back re-indexing its file;
// the next message that isn't an edit finds the index caught up with the
// document's last version.
func TestQueuedEditsIndexTheirFileBeforeTheNextRequest(t *testing.T) {
	t.Parallel()
	s := newServerWithWorkspace(t, io.Discard)
	uri := "file:///burst.php"
	s.handleMessage(notification(t, "textDocument/didOpen", map[string]any{
		"textDocument": map[string]any{"uri": uri, "languageId": "php", "version": 1, "text": "<?php\nclass A {}\n"},
	}))

	s.edits.queued = true
	s.handleMessage(didChangeMessage(t, uri, 2, "<?php\nclass B {}\n"))
	s.handleMessage(didChangeMessage(t, uri, 3, "<?php\nclass C {}\n"))
	if got := indexedText(s, uri); got != textpos.CoreText("<?php\nclass A {}\n") {
		t.Fatalf("indexed %q while the burst was still queued, want the version before it", got)
	}

	s.handleMessage(notification(t, "$/setTrace", map[string]any{"value": "off"}))
	if got := indexedText(s, uri); got != textpos.CoreText("<?php\nclass C {}\n") {
		t.Fatalf("after the burst, indexed %q, want its last version", got)
	}
}

// The message loop holds back indexing only while the next message is
// already there: once the input runs dry, the last edit is indexed.
func TestABurstIsIndexedWhenTheInputRunsDry(t *testing.T) {
	t.Parallel()
	s := newServerWithWorkspace(t, io.Discard)
	uri := "file:///burst.php"
	msgs := []*jsonRPCMessage{notification(t, "textDocument/didOpen", map[string]any{
		"textDocument": map[string]any{"uri": uri, "languageId": "php", "version": 1, "text": "<?php\n"},
	})}
	last := ""
	for v := 2; v <= 50; v++ {
		last = fmt.Sprintf("<?php\nclass V%d {}\n", v)
		msgs = append(msgs, didChangeMessage(t, uri, v, last))
	}
	s.reader = bufio.NewReaderSize(strings.NewReader(framed(t, msgs...)), readBufferSize)
	if err := s.Run(); err != nil {
		t.Fatal(err)
	}
	if got := indexedText(s, uri); got != textpos.CoreText(last) {
		t.Fatalf("indexed %q, want the burst's last version", got)
	}
	if len(s.edits.held) != 0 {
		t.Fatalf("indexing still held back for %v", s.edits.held)
	}
}

func TestMessageQueuedNeedsTheWholeNextMessage(t *testing.T) {
	t.Parallel()
	whole := framed(t, notification(t, "$/setTrace", map[string]any{"value": "off"}))
	for _, tc := range []struct {
		name, input string
		want        bool
	}{
		{"nothing", "", false},
		{"part of the header", whole[:10], false},
		{"header without the body", whole[:strings.Index(whole, "{")], false},
		{"part of the body", whole[:len(whole)-1], false},
		{"whole", whole, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := newServerWithWorkspace(t, io.Discard)
			s.reader = bufio.NewReaderSize(strings.NewReader(tc.input), readBufferSize)
			_, _ = s.reader.Peek(len(tc.input)) // fill the buffer, as a read would
			if got := s.messageQueued(); got != tc.want {
				t.Errorf("messageQueued() = %v, want %v", got, tc.want)
			}
		})
	}
}
