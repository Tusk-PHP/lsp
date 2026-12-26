package lsp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime/metrics"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// answers is a server's output: it hands each response to whoever waits for
// its id.
type answers struct {
	mu      sync.Mutex
	waiting map[int]chan answer
}

type answer struct {
	at        time.Time
	cancelled bool
	locations int
}

func (a *answers) Write(frame []byte) (int, error) {
	at := time.Now()
	_, body, _ := bytes.Cut(frame, []byte("\r\n\r\n"))
	var msg struct {
		ID     *int            `json:"id"`
		Method string          `json:"method"`
		Error  *rpcError       `json:"error"`
		Result json.RawMessage `json:"result"`
	}
	if json.Unmarshal(body, &msg) != nil || msg.ID == nil || msg.Method != "" {
		return len(frame), nil
	}
	a.mu.Lock()
	ch := a.waiting[*msg.ID]
	delete(a.waiting, *msg.ID)
	a.mu.Unlock()
	if ch != nil {
		ch <- answer{at, msg.Error != nil && msg.Error.Code == codeRequestCancelled, bytes.Count(msg.Result, []byte(`"uri"`))}
	}
	return len(frame), nil
}

// expect returns where the answer to the request id will arrive.
func (a *answers) expect(id int) chan answer {
	ch := make(chan answer, 1)
	a.mu.Lock()
	a.waiting[id] = ch
	a.mu.Unlock()
	return ch
}

func positionRequest(b *testing.B, id int, method, uri string, line, character int) *jsonRPCMessage {
	b.Helper()
	params, err := json.Marshal(map[string]any{
		"textDocument": map[string]any{"uri": uri}, "position": map[string]any{"line": line, "character": character},
		"context": map[string]any{"includeDeclaration": true},
	})
	if err != nil {
		b.Fatal(err)
	}
	raw := json.RawMessage(strconv.Itoa(id))
	return &jsonRPCMessage{JSONRPC: "2.0", ID: &raw, Method: method, Params: params}
}

// BenchmarkInteractiveDuringReferences times hover and completion while a
// number of searches for a widely used method run, half of which are
// cancelled 10 ms in. Each iteration is one hover and one completion, sent as
// an editor does: one at a time, with a pause between them. Run it with a set
// number of iterations, such as -benchtime=1000x. It reports, in milliseconds,
// percentiles of both, how long a cancelled search takes to answer, and the
// most heap in use; and fails if a search finds anything but what one alone
// does.
func BenchmarkInteractiveDuringReferences(b *testing.B) {
	root, err := filepath.Abs(filepath.Join("..", "..", "testdata", "laravel"))
	if err != nil {
		b.Fatal(err)
	}
	collection := filepath.Join(root, "vendor", "laravel", "framework", "src", "Illuminate", "Collections", "Collection.php")
	text, err := os.ReadFile(collection)
	if err != nil {
		b.Skip("testdata/laravel/vendor is missing: run `composer install --working-dir testdata/laravel`")
	}
	out := &answers{waiting: map[int]chan answer{}}
	s := NewServer(strings.NewReader(""), out, log.New(io.Discard, "", 0))
	raw := json.RawMessage("1")
	params, _ := json.Marshal(map[string]any{"rootUri": symbols.PathToURI(root), "capabilities": map[string]any{}})
	s.handleMessage(&jsonRPCMessage{JSONRPC: "2.0", ID: &raw, Method: "initialize", Params: params})
	s.handleMessage(&jsonRPCMessage{JSONRPC: "2.0", Method: "initialized", Params: json.RawMessage("{}")})
	<-s.mainFolder().settled
	<-s.mainFolder().modelsAnalyzed

	const page = "<?php\nuse App\\Models\\User;\n$names = collect(User::all())->map(fn ($u) => $u->name);\n$names->\n"
	pageURI, collectionURI := symbols.PathToURI(filepath.Join(root, "app", "page.php")), symbols.PathToURI(collection)
	s.handleMessage(didOpenMessage(b, pageURI, 1, page))
	s.handleMessage(didOpenMessage(b, collectionURI, 1, string(text)))
	declared := strings.Index(string(text), "public function map(") + len("public function m")
	line := strings.Count(string(text[:declared]), "\n")
	character := declared - strings.LastIndexByte(string(text[:declared]), '\n') - 1

	var ids sync.Mutex
	next := 1
	newID := func() int {
		ids.Lock()
		defer ids.Unlock()
		next++
		return next
	}
	// The message loop handles one message at a time.
	var loop sync.Mutex
	send := func(msg *jsonRPCMessage) {
		loop.Lock()
		defer loop.Unlock()
		s.handleMessage(msg)
	}
	search := func(cancel bool) (answer, time.Duration) {
		id := newID()
		answered := out.expect(id)
		send(positionRequest(b, id, "textDocument/references", collectionURI, line, character))
		if !cancel {
			return <-answered, 0
		}
		select {
		case a := <-answered:
			return a, 0
		case <-time.After(10 * time.Millisecond):
		}
		at := time.Now()
		send(&jsonRPCMessage{JSONRPC: "2.0", Method: "$/cancelRequest", Params: json.RawMessage(fmt.Sprintf(`{"id":%d}`, id))})
		a := <-answered
		return a, a.at.Sub(at)
	}
	alone, _ := search(false)
	if alone.locations < 100 {
		b.Fatalf("found %d uses of Collection::map()", alone.locations)
	}

	for _, searches := range []int{0, 1, 4, 16} {
		b.Run(fmt.Sprintf("searches=%d", searches), func(b *testing.B) {
			var mu sync.Mutex
			var hovers, completions, cancels, finished []time.Duration
			stop := make(chan struct{})
			var running sync.WaitGroup
			stopped := func() bool {
				select {
				case <-stop:
					return true
				default:
					return false
				}
			}
			for i := range searches {
				running.Go(func() {
					for n := i; !stopped(); n++ {
						cancel, start := n%2 == 1, time.Now()
						a, delay := search(cancel)
						mu.Lock()
						switch {
						case a.cancelled:
							cancels = append(cancels, delay)
						case a.locations != alone.locations:
							b.Errorf("a search found %d uses, want %d", a.locations, alone.locations)
						default:
							finished = append(finished, a.at.Sub(start))
						}
						mu.Unlock()
					}
				})
			}
			heap := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
			var peak uint64
			running.Go(func() {
				for !stopped() {
					metrics.Read(heap)
					peak = max(peak, heap[0].Value.Uint64())
					time.Sleep(2 * time.Millisecond)
				}
			})
			ask := func(method string, line, character int) time.Duration {
				id := newID()
				answered := out.expect(id)
				msg := positionRequest(b, id, method, pageURI, line, character)
				start := time.Now()
				send(msg)
				a := <-answered
				time.Sleep(2 * time.Millisecond)
				return a.at.Sub(start)
			}
			for b.Loop() {
				hovers = append(hovers, ask("textDocument/hover", 2, 32))
				completions = append(completions, ask("textDocument/completion", 3, 8))
			}
			close(stop)
			running.Wait()
			report := func(name string, times []time.Duration, percentiles ...int) {
				slices.Sort(times)
				for _, p := range percentiles {
					if len(times) > 0 {
						b.ReportMetric(float64(times[(len(times)-1)*p/100].Microseconds())/1000, fmt.Sprintf("%s-p%d-ms", name, p))
					}
				}
			}
			report("hover", hovers, 50, 95, 99)
			report("completion", completions, 50, 95, 99)
			report("cancel", cancels, 50, 95, 99)
			report("search", finished, 50)
			b.ReportMetric(float64(peak)/(1<<20), "peak-heap-MB")
			b.ReportMetric(0, "ns/op")
		})
	}
}
