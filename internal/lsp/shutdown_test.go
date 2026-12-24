package lsp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// shutDown sends shutdown and checks that it succeeds.
func (h *lspHarness) shutDown() {
	h.t.Helper()
	id := h.send("shutdown", nil)
	if resp := h.nextResponse(); resp["id"] != float64(id) || resp["error"] != nil {
		h.t.Fatalf("shutdown succeeds, got %v", resp)
	}
}

func TestRequestsAfterShutdownAreInvalid(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	defer h.close()
	h.initialize(t.TempDir())
	h.shutDown()

	for _, method := range []string{"workspace/symbol", "textDocument/hover", "shutdown", "initialize", "$/cancelRequest", "tusk/noSuchMethod"} {
		id := h.send(method, map[string]any{"query": "Zebra"})
		resp := h.nextResponse()
		if _, answered := resp["result"]; resp["id"] != float64(id) || errorCode(resp) != float64(codeInvalidRequest) || answered {
			t.Errorf("%s after shutdown is answered InvalidRequest and nothing else, got %v", method, resp)
		}
	}
}

func TestNotificationsAfterShutdownAreIgnored(t *testing.T) {
	t.Parallel()
	var out, logs bytes.Buffer
	s := newServerWithWorkspace(t, &out)
	s.logger = log.New(&logs, "", 0)
	uri := symbols.PathToURI(s.mainFolder().root + "/Open.php")
	s.openDocument(uri, 1, "<?php\n")
	s.handleMessage(notification(t, "shutdown", nil))
	out.Reset()

	other := symbols.PathToURI(s.mainFolder().root + "/Other.php")
	s.handleMessage(notification(t, "textDocument/didOpen", map[string]any{
		"textDocument": map[string]any{"uri": other, "languageId": "php", "version": 1, "text": "<?php\nclass Other {}\n"},
	}))
	s.handleMessage(didChangeMessage(t, uri, 2, "<?php\nclass Changed {}\n"))
	s.handleMessage(notification(t, "textDocument/didClose", map[string]any{"textDocument": map[string]any{"uri": uri}}))
	// The client's reply to a request the server sent is no request.
	id := json.RawMessage(`1`)
	s.handleMessage(&jsonRPCMessage{JSONRPC: "2.0", ID: &id})

	if out.Len() != 0 {
		t.Errorf("something was sent after shutdown: %s", out.String())
	}
	if _, open := s.docs.Get(other); open || s.mainFolder().index().HasFile(other) {
		t.Error("a didOpen after shutdown opened or indexed the document")
	}
	if text, _ := s.docs.Text(uri); text != "<?php\n" {
		t.Errorf("the open document changed or closed after shutdown: %q", text)
	}
	if !strings.Contains(logs.String(), "textDocument/didOpen arrived after shutdown") {
		t.Errorf("the ignored didOpen was not logged: %q", logs.String())
	}
}

func TestRequestsRunningAtShutdownAreStillAnsweredOnce(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	defer h.close()
	h.initialize(t.TempDir())

	finish := make(chan struct{})
	start := func(id string) {
		raw := json.RawMessage(id)
		started := make(chan struct{})
		h.server.answerCancellable(&jsonRPCMessage{ID: &raw, Method: "textDocument/references"}, func(ctx context.Context) (any, *rpcError) {
			close(started)
			select {
			case <-ctx.Done():
			case <-finish:
			}
			return []string{"answer"}, nil
		})
		<-started
	}
	start(`900`)
	start(`901`)
	h.shutDown()

	h.notify("$/cancelRequest", map[string]any{"id": 900})
	if resp := h.nextResponse(); resp["id"] != float64(900) || errorCode(resp) != float64(codeRequestCancelled) {
		t.Fatalf("a request cancelled after shutdown is answered RequestCancelled, got %v", resp)
	}
	close(finish)
	if resp := h.nextResponse(); resp["id"] != float64(901) || resp["result"] == nil {
		t.Fatalf("a request running at shutdown is answered, got %v", resp)
	}
	h.expectOnlyProbe()
}

func TestExitStatusTellsWhetherShutdownCameFirst(t *testing.T) {
	t.Parallel()
	id := json.RawMessage(`1`)
	shutdown := &jsonRPCMessage{JSONRPC: "2.0", ID: &id, Method: "shutdown"}
	for _, tc := range []struct {
		name        string
		initialized bool
		before      []*jsonRPCMessage
		want        int
	}{
		{"before initialize", false, nil, 1},
		{"after a shutdown rejected before initialize", false, []*jsonRPCMessage{shutdown}, 1},
		{"without shutdown", true, nil, 1},
		{"after shutdown", true, []*jsonRPCMessage{shutdown}, 0},
		{"after a repeated shutdown", true, []*jsonRPCMessage{shutdown, shutdown}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := NewServer(strings.NewReader(""), io.Discard, log.New(io.Discard, "", 0))
			if tc.initialized {
				s = newServerWithWorkspace(t, io.Discard)
			}
			var codes []int
			s.exitFunc = func(code int) { codes = append(codes, code) }
			for _, msg := range tc.before {
				s.handleMessage(msg)
			}
			s.handleMessage(&jsonRPCMessage{JSONRPC: "2.0", Method: "exit"})
			if !slices.Equal(codes, []int{tc.want}) {
				t.Errorf("exit statuses %v, want one %d", codes, tc.want)
			}
		})
	}
}

// Closing the input without exit isn't in the specification: the server stops
// without an error, so the process ends with status 0.
func TestEndOfInputWithoutExitStopsTheServer(t *testing.T) {
	t.Parallel()
	s := NewServer(strings.NewReader(""), io.Discard, log.New(io.Discard, "", 0))
	s.exitFunc = func(code int) { t.Errorf("the end of the input called exit with %d", code) }
	if err := s.Run(); err != nil {
		t.Errorf("the end of the input is no error, got %v", err)
	}
}
