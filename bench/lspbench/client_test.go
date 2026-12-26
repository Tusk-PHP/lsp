package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestClientStopsAServerThatStopsReading starts a "server" that never reads
// its input. Once the pipe is full a write would block forever; the client
// must give up, stop the process and fail every later request at once.
func TestClientStopsAServerThatStopsReading(t *testing.T) {
	old := writeTimeout
	writeTimeout = 200 * time.Millisecond
	t.Cleanup(func() { writeTimeout = old })

	c, err := StartClient([]string{"sleep", "60"}, t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Shutdown)

	big := strings.Repeat("x", 32<<10)
	start := time.Now()
	var sendErr error
	for range 16 { // 512 KB: well past any pipe buffer
		if sendErr = c.Notify("textDocument/didOpen", map[string]string{"text": big}); sendErr != nil {
			break
		}
	}
	if sendErr == nil {
		t.Fatal("expected a write to a server that never reads to fail")
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("giving up took %s", took)
	}

	select {
	case <-c.exited:
	case <-time.After(5 * time.Second):
		t.Fatal("expected the stalled server to be stopped")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := c.Call(ctx, "textDocument/hover", nil); err == nil || ctx.Err() != nil {
		t.Fatalf("a later request should fail at once, got err=%v ctx=%v", err, ctx.Err())
	}
}

// What a server prints just before it dies says why, and so does how it ended.
func TestClientReportsHowTheServerEnded(t *testing.T) {
	for i := 0; i < 20; i++ {
		c, err := StartClient([]string{"sh", "-c", "head -c 200000 /dev/zero | tr '\\0' x >&2; echo last words >&2; exit 3"}, t.TempDir(), nil)
		if err != nil {
			t.Fatal(err)
		}
		<-c.exited
		if !strings.HasSuffix(c.Stderr(), "last words\n") {
			t.Fatalf("run %d: the end of stderr was lost, %d bytes kept", i, len(c.Stderr()))
		}
		_, err = c.Call(context.Background(), "textDocument/hover", nil)
		if err == nil || err.Error() != "server exited: exit status 3" {
			t.Fatalf("a request to a server that has exited fails with %v", err)
		}
	}
}

func TestClientReportsAnExitWhileARequestWaits(t *testing.T) {
	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close(); w.Close() })
	c := &Client{cmd: cmd, stdin: w, pending: map[int64]chan rpcMessage{}, exited: make(chan struct{})}
	close(c.exited)
	if _, err := c.Call(context.Background(), "textDocument/hover", nil); err == nil || err.Error() != "server exited: exit status 0" {
		t.Fatalf("a request the server exits on fails with %v", err)
	}
}

// A server that closes its input and goes on hasn't exited: the failed write
// is all there is to report.
func TestClientReportsAClosedInput(t *testing.T) {
	old := exitGrace
	exitGrace = 50 * time.Millisecond
	t.Cleanup(func() { exitGrace = old })
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	r.Close()
	t.Cleanup(func() { w.Close() })
	c := &Client{stdin: w, pending: map[int64]chan rpcMessage{}, exited: make(chan struct{})}
	if _, err := c.Call(context.Background(), "textDocument/hover", nil); !errors.Is(err, syscall.EPIPE) {
		t.Fatalf("a request to a closed input fails with %v", err)
	}
}
