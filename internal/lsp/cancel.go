package lsp

import (
	"bytes"
	"context"
	"encoding/json"
	"sync"
)

// codeRequestCancelled answers a request the client cancelled with
// $/cancelRequest.
const codeRequestCancelled = -32800

// codeInternalError answers a request whose handler panicked.
const codeInternalError = -32603

// inflightRequests are the requests answered off the message loop that have
// not been answered yet, each with the function that cancels its context.
// The zero value is ready to use.
type inflightRequests struct {
	mu     sync.Mutex
	cancel map[string]context.CancelFunc
}

// requestKey is id's JSON, which is how the client writes the same id again
// in $/cancelRequest.
func requestKey(id json.RawMessage) string {
	return string(bytes.TrimSpace(id))
}

// start registers the request id and returns the context its work runs
// under, cancelled by $/cancelRequest for id.
func (r *inflightRequests) start(id *json.RawMessage) context.Context {
	if id == nil {
		return context.Background()
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.mu.Lock()
	if r.cancel == nil {
		r.cancel = make(map[string]context.CancelFunc)
	}
	r.cancel[requestKey(*id)] = cancel
	r.mu.Unlock()
	return ctx
}

// finish forgets the request id, so that a later $/cancelRequest for it does
// nothing, and releases its context.
func (r *inflightRequests) finish(id *json.RawMessage) {
	if id == nil {
		return
	}
	key := requestKey(*id)
	r.mu.Lock()
	cancel := r.cancel[key]
	delete(r.cancel, key)
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// cancelRequest cancels the request id, if it is still running.
func (r *inflightRequests) cancelRequest(id json.RawMessage) {
	r.mu.Lock()
	cancel := r.cancel[requestKey(id)]
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// handleCancelRequest cancels the work of a request answered off the message
// loop. That request still gets its one answer, RequestCancelled, from the
// goroutine that runs it. A request already answered, or answered on the
// message loop, which is done before this notification is read, is left as
// it is.
func (s *Server) handleCancelRequest(msg *jsonRPCMessage) {
	var params struct {
		ID json.RawMessage `json:"id"`
	}
	if json.Unmarshal(msg.Params, &params) != nil || len(params.ID) == 0 {
		return
	}
	s.requests.cancelRequest(params.ID)
}

// answerCancellable answers msg off the message loop with what answer
// returns, under a context that $/cancelRequest for msg's id cancels. Once
// that context is cancelled, the answer is RequestCancelled whatever answer
// returned, so a result cut short is never sent as if it were complete.
// answer returns either a result or an error to send instead; if it panics,
// the answer is InternalError.
func (s *Server) answerCancellable(msg *jsonRPCMessage, answer func(ctx context.Context) (any, *rpcError)) {
	ctx := s.requests.start(msg.ID)
	s.unanswered.CompareAndSwap(msg.ID, nil)
	s.goSafe(msg.Method, func() {
		defer s.requests.finish(msg.ID)
		answered := false
		defer func() {
			if !answered {
				s.sendPanicError(msg.ID, msg.Method)
			}
		}()
		result, rpcErr := answer(ctx)
		switch {
		case ctx.Err() != nil:
			s.sendError(msg.ID, codeRequestCancelled, msg.Method+": cancelled")
		case rpcErr != nil:
			s.sendError(msg.ID, rpcErr.Code, rpcErr.Message)
		default:
			s.sendResponse(msg.ID, result)
		}
		answered = true
	})
}
