package lsp

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func progressClient() map[string]interface{} {
	client := watchingClient()
	client["window"] = map[string]interface{}{"workDoneProgress": true}
	return client
}

func startProgressProject(t *testing.T, capabilities map[string]interface{}) (*lspHarness, string) {
	t.Helper()
	return startWatchedProject(t, map[string]string{
		"composer.json":                   `{"name": "app/app"}`,
		"vendor/composer/installed.json":  `{"packages": [{"name": "acme/lib", "install-path": "../acme/lib", "autoload": {"psr-4": {"Acme\\": "src/"}}}]}`,
		"vendor/acme/lib/src/Widget.php":  "<?php\nnamespace Acme;\nclass Widget {}\n",
		"vendor/acme/lib/src/Factory.php": "<?php\nnamespace Acme;\nclass Factory {}\n",
		"app/Order.php":                   "<?php\nnamespace App;\nclass Order { public function widget(): \\Acme\\Widget { return new \\Acme\\Widget(); } }\n",
		"app/Invoice.php":                 "<?php\nnamespace App;\nclass Invoice {}\n",
	}, capabilities, nil)
}

// progressEvent is a $/progress value the client received, with its token.
type progressEvent struct {
	token   interface{}
	kind    string
	title   string
	message string
}

// awaitProgressEnd returns the $/progress values the client receives up to
// the end on token, or on any token when token is nil, and the tokens the
// server asked the client to create meanwhile. The responses that come with
// them are left for readResponse.
func awaitProgressEnd(t *testing.T, h *lspHarness, token interface{}) (events []progressEvent, created []interface{}) {
	t.Helper()
	receive := func(msg map[string]interface{}) {
		switch msg["method"] {
		case "window/workDoneProgress/create":
			created = append(created, msg["params"].(map[string]interface{})["token"])
		case nil:
			h.early = append(h.early, msg)
		}
	}
	deadline := time.After(serverTimeout)
	for {
		select {
		case msg := <-h.responses:
			receive(msg)
		case msg := <-h.notes:
			if msg["method"] != "$/progress" {
				continue
			}
			params := msg["params"].(map[string]interface{})
			value := params["value"].(map[string]interface{})
			e := progressEvent{token: params["token"], kind: value["kind"].(string)}
			e.title, _ = value["title"].(string)
			e.message, _ = value["message"].(string)
			events = append(events, e)
			if e.kind == "end" && (token == nil || e.token == token) {
				// What the server sent before the end is queued by now.
				for len(h.responses) > 0 {
					receive(<-h.responses)
				}
				return events, created
			}
		case <-deadline:
			t.Fatalf("no $/progress end; received %v", events)
		}
	}
}

func TestIndexingReportsProgressToClientsThatTakeIt(t *testing.T) {
	t.Parallel()
	h, _ := startProgressProject(t, progressClient())
	events, created := awaitProgressEnd(t, h, nil)
	if len(created) != 1 {
		t.Fatalf("one progress is created for indexing, got %v", created)
	}
	token := created[0]
	if events[0].kind != "begin" || events[0].token != token || events[0].title != "Indexing" {
		t.Errorf("progress begins with the token created: %+v", events[0])
	}
	reports := 0
	for _, e := range events[1 : len(events)-1] {
		if e.kind != "report" || e.token != token || !strings.HasSuffix(e.message, " files") && e.message != "1 file" {
			t.Errorf("between begin and end come reports of files indexed: %+v", e)
		}
		reports++
	}
	if reports == 0 {
		t.Error("at least the final count is reported")
	}
	last := events[len(events)-1]
	if last.token != token || last.message != "Indexed 4 files" {
		t.Errorf("progress ends with the files indexed, project and vendor: %+v", last)
	}
	h.await("indexing", h.server.mainFolder().indexed)
}

func TestIndexingReportsNoProgressToOtherClients(t *testing.T) {
	t.Parallel()
	h, _ := startProgressProject(t, watchingClient())
	h.await("indexing", h.server.mainFolder().indexed)
	h.await("settling", h.server.mainFolder().settled)
	quiet := time.After(300 * time.Millisecond)
	for {
		select {
		case msg := <-h.responses:
			if msg["method"] == "window/workDoneProgress/create" {
				t.Errorf("a client without window.workDoneProgress is asked to create progress: %v", msg)
			}
		case msg := <-h.notes:
			if msg["method"] == "$/progress" {
				t.Errorf("a client without window.workDoneProgress is sent progress: %v", msg)
			}
		case <-quiet:
			return
		}
	}
}

func TestComposerReindexReportsProgress(t *testing.T) {
	t.Parallel()
	h, root := startProgressProject(t, progressClient())
	awaitProgressEnd(t, h, nil)
	h.await("indexing", h.server.mainFolder().indexed)

	writeProjectFiles(t, root, map[string]string{
		"vendor/acme/lib/src/Gadget.php": "<?php\nnamespace Acme;\nclass Gadget extends Widget {}\n",
	})
	notifyWatched(h, root, "vendor/composer/installed.json")
	events, created := awaitProgressEnd(t, h, nil)
	if len(created) != 1 || events[0].kind != "begin" || events[0].title != "Re-indexing" || events[0].token != created[0] {
		t.Fatalf("a Composer change re-indexes with progress: created %v, %+v", created, events)
	}
	if last := events[len(events)-1]; last.message != "Indexed 3 files" {
		t.Errorf("the re-indexing ends with the vendor files indexed: %+v", last)
	}
}

func TestRequestsReportProgressOnTheirWorkDoneToken(t *testing.T) {
	t.Parallel()
	h, root := startProgressProject(t, watchingClient())
	h.await("indexing", h.server.mainFolder().indexed)
	widget := symbols.PathToURI(filepath.Join(root, "vendor/acme/lib/src/Widget.php"))
	openDocument(h, widget, "<?php\nnamespace Acme;\nclass Widget {}\n")

	id := h.send("textDocument/references", map[string]interface{}{
		"textDocument":  map[string]interface{}{"uri": widget},
		"position":      map[string]interface{}{"line": 2, "character": 7},
		"context":       map[string]interface{}{"includeDeclaration": true},
		"workDoneToken": "refs-1",
	})
	events, _ := awaitProgressEnd(t, h, "refs-1")
	if len(events) != 2 || events[0].kind != "begin" || events[0].token != "refs-1" || events[0].title != "Finding references" {
		t.Errorf("references begin and end progress on the client's token: %+v", events)
	}
	if resp := h.readResponse(id); resp["error"] != nil {
		t.Fatalf("references answered: %v", resp)
	}

	id = h.send("workspace/symbol", map[string]interface{}{"query": "Widget", "workDoneToken": 7})
	events, _ = awaitProgressEnd(t, h, float64(7))
	if len(events) != 2 || events[0].kind != "begin" || events[0].token != float64(7) {
		t.Errorf("workspace symbols begin and end progress on an integer token: %+v", events)
	}
	h.readResponse(id)

	id = h.send("workspace/symbol", map[string]interface{}{"query": "Widget"})
	h.readResponse(id)
	select {
	case msg := <-h.notes:
		if msg["method"] == "$/progress" {
			t.Errorf("a request without a token reports no progress: %v", msg)
		}
	case <-time.After(100 * time.Millisecond):
	}
}

func TestThrottledReportsSendOneReportPerTickAtMost(t *testing.T) {
	tick := make(chan time.Time)
	stop := make(chan struct{})
	// Each read of the count takes the next value the test sends, so the
	// test steps the loop one tick at a time.
	counts := make(chan int64)
	var reports []int64
	last := make(chan int64)
	go func() {
		last <- throttledReports(tick, stop, func() int64 { return <-counts }, func(n int64) { reports = append(reports, n) })
	}()
	tick <- time.Time{}
	counts <- 120 // many files between two ticks: one report
	tick <- time.Time{}
	counts <- 120 // nothing indexed since: no report
	tick <- time.Time{}
	counts <- 4000
	close(stop)
	counts <- 4100 // indexed after the last tick, before the end
	if got := <-last; got != 4100 {
		t.Errorf("the last count is returned: %d", got)
	}
	want := []int64{120, 4000, 4100}
	if !slices.Equal(reports, want) {
		t.Fatalf("reports %v, want %v", reports, want)
	}
}

func TestFilesMessageGroupsThousands(t *testing.T) {
	for n, want := range map[int64]string{0: "0 files", 1: "1 file", 999: "999 files", 12000: "12,000 files", 1234567: "1,234,567 files"} {
		if got := filesMessage(n); got != want {
			t.Errorf("filesMessage(%d) = %q, want %q", n, got, want)
		}
	}
}

// The end of a request's progress and its response are sent together, so a
// test that waits for one may find the other queued beside it. Neither that
// response nor a token created before the end is lost.
func TestAwaitProgressEndLosesNoMessage(t *testing.T) {
	t.Parallel()
	for range 50 { // a select picks among the queued messages at random
		h := &lspHarness{t: t, responses: make(chan map[string]interface{}, 8), notes: make(chan map[string]interface{}, 8)}
		h.responses <- map[string]interface{}{"id": float64(1), "method": "window/workDoneProgress/create", "params": map[string]interface{}{"token": "t"}}
		h.responses <- map[string]interface{}{"id": float64(3), "result": "found"}
		for _, kind := range []string{"begin", "end"} {
			h.notes <- map[string]interface{}{"method": "$/progress", "params": map[string]interface{}{"token": "t", "value": map[string]interface{}{"kind": kind}}}
		}
		events, created := awaitProgressEnd(t, h, "t")
		if len(events) != 2 || len(created) != 1 {
			t.Fatalf("events %+v, created %v, want a begin, an end and one token", events, created)
		}
		if resp := h.readResponse(3); resp["result"] != "found" {
			t.Fatalf("response 3 = %v", resp)
		}
	}
}
