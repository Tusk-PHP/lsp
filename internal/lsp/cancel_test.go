package lsp

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

// nextResponse is the next response the server sends.
func (h *lspHarness) nextResponse() map[string]interface{} {
	h.t.Helper()
	select {
	case msg := <-h.responses:
		return msg
	case <-time.After(5 * time.Second):
		h.t.Fatal("timeout waiting for a response")
		return nil
	}
}

// expectOnlyProbe sends a request the server answers at once and checks
// that its answer is the next response: nothing else was sent before it.
func (h *lspHarness) expectOnlyProbe() {
	h.t.Helper()
	probe := h.send("tusk/noSuchMethod", nil)
	if resp := h.nextResponse(); resp["id"] != float64(probe) {
		h.t.Fatalf("the probe's answer is the next response, got %v", resp)
	}
}

func errorCode(resp map[string]interface{}) any {
	rpcErr, _ := resp["error"].(map[string]interface{})
	return rpcErr["code"]
}

func TestCancelRequest(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	defer h.close()
	h.initialize(t.TempDir())
	req := bladeRequest{uri: "file:///nowhere.php", source: ""}

	// A running request answers RequestCancelled.
	{
		for _, id := range []string{`900`, `"text-id"`} {
			raw := json.RawMessage(id)
			started := make(chan struct{})
			h.server.answerInBackground(&jsonRPCMessage{ID: &raw, Method: "textDocument/references"}, req, func(ctx context.Context) any {
				close(started)
				select {
				case <-ctx.Done():
				case <-time.After(5 * time.Second):
				}
				return []string{"cut short"}
			})
			<-started
			h.notify("$/cancelRequest", map[string]any{"id": raw})
			resp := h.nextResponse()
			if got, _ := json.Marshal(resp["id"]); string(got) != id || errorCode(resp) != float64(codeRequestCancelled) || resp["result"] != nil {
				t.Fatalf("a cancelled request %s is answered RequestCancelled and nothing else, got %v", id, resp)
			}
			h.expectOnlyProbe()
		}
	}

	// A request already answered sends nothing more.
	{
		raw := json.RawMessage(`901`)
		h.server.answerInBackground(&jsonRPCMessage{ID: &raw, Method: "textDocument/references"}, req, func(context.Context) any {
			return []string{"answer"}
		})
		if resp := h.nextResponse(); resp["id"] != float64(901) || resp["result"] == nil {
			t.Fatalf("the request is answered, got %v", resp)
		}
		h.notify("$/cancelRequest", map[string]any{"id": 901})
		h.expectOnlyProbe()
	}

	// A cancel for an unknown id, or without one, is ignored.
	{
		h.notify("$/cancelRequest", map[string]any{"id": 12345})
		h.notify("$/cancelRequest", map[string]any{"id": "unknown"})
		h.notify("$/cancelRequest", map[string]any{})
		h.notify("$/cancelRequest", "not params")
		h.expectOnlyProbe()
	}

	// A request leaves the table right after its answer is sent.
	waitFor(t, "every answered request to leave the in-flight table", func() bool {
		h.server.requests.mu.Lock()
		defer h.server.requests.mu.Unlock()
		return len(h.server.requests.cancel) == 0
	})
}
