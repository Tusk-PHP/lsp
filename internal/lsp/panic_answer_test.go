package lsp

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"strings"
	"testing"
)

func errorOnly(resp map[string]interface{}, id float64) bool {
	_, hasResult := resp["result"]
	return resp["id"] == id && errorCode(resp) == float64(codeInternalError) && !hasResult
}

func TestPanicOffTheLoopAnswersTheRequestOnce(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	defer h.close()
	h.initialize(t.TempDir())

	raw := json.RawMessage(`900`)
	h.server.answerCancellable(&jsonRPCMessage{ID: &raw, Method: "textDocument/references"}, func(context.Context) (any, *rpcError) {
		panic("broken answer")
	})
	if resp := h.nextResponse(); !errorOnly(resp, 900) {
		t.Fatalf("a request whose answer panics gets InternalError, got %v", resp)
	}
	waitFor(t, "the request to leave the in-flight table", func() bool {
		h.server.requests.mu.Lock()
		defer h.server.requests.mu.Unlock()
		return len(h.server.requests.cancel) == 0
	})
	h.expectOnlyProbe()
}

// guardedAnswers handles msg with handle as the message loop does, and returns
// the messages sent by the time settle returns. No loop is running, so the
// test is the only one to handle messages.
func guardedAnswers(t *testing.T, msg *jsonRPCMessage, handle func(*Server, *jsonRPCMessage), settle func(*Server)) []map[string]interface{} {
	t.Helper()
	var out syncBuffer
	s := NewServer(strings.NewReader(""), &out, log.New(io.Discard, "", 0))
	s.handleGuarded(msg, func(msg *jsonRPCMessage) { handle(s, msg) })
	if settle != nil {
		settle(s)
	}
	var sent []map[string]interface{}
	for _, frame := range strings.Split(out.String(), "Content-Length: ")[1:] {
		_, body, _ := strings.Cut(frame, "\r\n\r\n")
		var resp map[string]interface{}
		if err := json.Unmarshal([]byte(body), &resp); err != nil {
			t.Fatalf("%v in %q", err, body)
		}
		sent = append(sent, resp)
	}
	return sent
}

func hoverRequest() *jsonRPCMessage {
	raw := json.RawMessage(`900`)
	return &jsonRPCMessage{ID: &raw, Method: "textDocument/hover"}
}

func TestPanicOnTheLoopAnswersTheRequestOnce(t *testing.T) {
	t.Parallel()
	for name, handle := range map[string]func(*Server, *jsonRPCMessage){
		"before the answer": func(*Server, *jsonRPCMessage) { panic("broken handler") },
		"encoding the result": func(s *Server, msg *jsonRPCMessage) {
			s.sendResponse(msg.ID, panickingResult{})
		},
	} {
		if sent := guardedAnswers(t, hoverRequest(), handle, nil); len(sent) != 1 || !errorOnly(sent[0], 900) {
			t.Errorf("panic %s: the request gets one InternalError, got %v", name, sent)
		}
	}

	sent := guardedAnswers(t, hoverRequest(), func(s *Server, msg *jsonRPCMessage) {
		s.sendResponse(msg.ID, "answer")
		panic("after the answer")
	}, nil)
	if len(sent) != 1 || sent[0]["result"] != "answer" {
		t.Errorf("the answer sent before the panic is the only one, got %v", sent)
	}

	sent = guardedAnswers(t, hoverRequest(), func(s *Server, msg *jsonRPCMessage) {
		s.sendError(msg.ID, -32602, "bad params")
		panic("after the error")
	}, nil)
	if len(sent) != 1 || errorCode(sent[0]) != float64(-32602) {
		t.Errorf("the error sent before the panic is the only one, got %v", sent)
	}
}

func TestPanicAfterHandingARequestOverLeavesTheAnswerToTheGoroutine(t *testing.T) {
	t.Parallel()
	loopDone := make(chan struct{})
	sent := guardedAnswers(t, hoverRequest(), func(s *Server, msg *jsonRPCMessage) {
		s.answerCancellable(msg, func(context.Context) (any, *rpcError) {
			<-loopDone
			return "answer", nil
		})
		panic("after handing the request over")
	}, func(s *Server) {
		close(loopDone)
		waitFor(t, "the request to be answered", func() bool {
			s.requests.mu.Lock()
			defer s.requests.mu.Unlock()
			return len(s.requests.cancel) == 0
		})
	})
	if len(sent) != 1 || sent[0]["result"] != "answer" {
		t.Errorf("the goroutine's answer is the only one, got %v", sent)
	}
}

func TestPanicOnAMessageThatExpectsNoAnswerSendsNothing(t *testing.T) {
	t.Parallel()
	response := hoverRequest()
	response.Method = ""
	for name, msg := range map[string]*jsonRPCMessage{"notification": {Method: "textDocument/didSave"}, "client's response": response} {
		if sent := guardedAnswers(t, msg, func(*Server, *jsonRPCMessage) { panic("broken handler") }, nil); len(sent) != 0 {
			t.Errorf("a %s gets no answer, got %v", name, sent)
		}
	}
}

type panickingResult struct{}

func (panickingResult) MarshalJSON() ([]byte, error) { panic("broken encoder") }

func TestStrictModeRepanicsFromAHandler(t *testing.T) {
	t.Parallel()
	s := NewServer(strings.NewReader(""), io.Discard, log.New(io.Discard, "", 0))
	s.SetStrict(true)
	defer func() {
		if r := recover(); r != "broken handler" {
			t.Errorf("strict mode raises the handler's own panic again, got %v", r)
		}
	}()
	raw := json.RawMessage(`900`)
	s.handleGuarded(&jsonRPCMessage{ID: &raw, Method: "textDocument/hover"}, func(*jsonRPCMessage) { panic("broken handler") })
}
