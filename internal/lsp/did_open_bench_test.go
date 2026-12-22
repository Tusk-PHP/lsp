package lsp

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Tusk-PHP/lsp/internal/session"
)

type publishSignal chan struct{}

func (p publishSignal) Write(frame []byte) (int, error) {
	if bytes.Contains(frame, []byte("textDocument/publishDiagnostics")) {
		p <- struct{}{}
	}
	return len(frame), nil
}

// largeClass is a class with n methods.
func largeClass(n int) string {
	var src strings.Builder
	src.WriteString("<?php\n\nnamespace App;\n\nclass Big\n{\n")
	for i := range n {
		m := strconv.Itoa(i)
		src.WriteString("    public function m" + m + "(Foo $foo): int\n    {\n        $x = $foo->bar(" + m + ");\n        return strlen((string) $x);\n    }\n\n")
	}
	src.WriteString("}\n")
	return src.String()
}

func BenchmarkDidOpenLargeFile(b *testing.B) {
	uri := "file:///big.php"
	published := make(publishSignal, 1)
	s := newServerWithWorkspace(b, published)
	s.mainFolder().analysis = session.New(s.mainFolder().workspace, session.Options{})
	open := didOpenMessage(b, uri, 1, largeClass(900))
	closeParams, err := json.Marshal(map[string]any{"textDocument": map[string]any{"uri": uri}})
	if err != nil {
		b.Fatal(err)
	}
	closeMsg := &jsonRPCMessage{JSONRPC: "2.0", Method: "textDocument/didClose", Params: closeParams}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s.handleMessage(open)
		b.StopTimer()
		<-published
		s.handleMessage(closeMsg)
		for !s.docIndexIdle(uri) {
			time.Sleep(time.Millisecond)
		}
		b.StartTimer()
	}
}
