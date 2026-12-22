package lsp

import (
	"encoding/json"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/Tusk-PHP/lsp/internal/protocol"
)

// progressInterval is how often indexing progress is reported at most.
const progressInterval = 100 * time.Millisecond

// workDone reports one piece of work's progress to the client on token. A
// workDone without a token reports nothing.
type workDone struct {
	s     *Server
	token any
}

func (w workDone) send(value any) {
	if w.token == nil {
		return
	}
	w.s.sendNotification("$/progress", protocol.ProgressParams{Token: w.token, Value: value})
}

func (w workDone) begin(title, message string) {
	w.send(protocol.WorkDoneProgressBegin{Kind: "begin", Title: title, Message: message})
}

func (w workDone) report(message string) {
	w.send(protocol.WorkDoneProgressReport{Kind: "report", Message: message})
}

func (w workDone) end(message string) {
	w.send(protocol.WorkDoneProgressEnd{Kind: "end", Message: message})
}

// requestProgressTitles names the requests that report progress on the
// workDoneToken a client sends with them. They have no measure of how far
// they are, so they report a begin and an end.
var requestProgressTitles = map[string]string{
	"textDocument/references": "Finding references",
	"textDocument/rename":     "Renaming",
	"workspace/symbol":        "Searching symbols",
}

// beginRequestProgress begins progress on the workDoneToken msg carries,
// when it carries one; the caller ends it before answering.
func (s *Server) beginRequestProgress(msg *jsonRPCMessage) workDone {
	var params protocol.WorkDoneProgressParams
	if json.Unmarshal(msg.Params, &params) != nil || len(params.WorkDoneToken) == 0 || string(params.WorkDoneToken) == "null" {
		return workDone{}
	}
	title, ok := requestProgressTitles[msg.Method]
	if !ok {
		title = msg.Method
	}
	w := workDone{s: s, token: params.WorkDoneToken}
	w.begin(title, "")
	return w
}

// reportIndexing reports, to a client that takes work done progress, how
// many files indexing has put in the index ("12,000 files"), at most every
// progressInterval, until the returned stop is called; stop sends the end
// and returns once it is sent. The total isn't known while files are still
// being found (the walk runs only a few files ahead of the parsing), so no
// percentage is given. With eager the progress begins at once; otherwise it
// begins only once a file is indexed, so a refresh that re-reads saved files
// shows nothing and a Composer change shows the re-indexing of its packages.
// The last count is reported before the end, however soon indexing ends.
func (s *Server) reportIndexing(f *folder, title string, eager bool) (stop func()) {
	if !s.clientSupportsWorkDoneProgress {
		return func() {}
	}
	base := f.workspace.FilesIndexed()
	w := workDone{s: s}
	start := func(message string) {
		w.token = "tusk-php/indexing/" + strconv.FormatInt(atomic.AddInt64(&s.requestIDCounter, 1), 10)
		s.sendServerRequest("window/workDoneProgress/create", protocol.WorkDoneProgressCreateParams{Token: w.token})
		w.begin(title, message)
	}
	if eager {
		start("")
	}
	stopped := make(chan struct{})
	done := make(chan struct{})
	s.goSafe("indexingProgress", func() {
		defer close(done)
		ticker := time.NewTicker(progressInterval)
		defer ticker.Stop()
		last := throttledReports(ticker.C, stopped, func() int64 { return f.workspace.FilesIndexed() - base }, func(n int64) {
			if w.token == nil {
				start(filesMessage(n))
				return
			}
			w.report(filesMessage(n))
		})
		w.end("Indexed " + filesMessage(last))
	})
	return func() {
		close(stopped)
		<-done
	}
}

// throttledReports calls report with count() on each tick at which it
// changed since the last report, and once more when stop is closed if it
// changed since, and returns the last count. However fast files are indexed,
// there is one report per tick at most.
func throttledReports(tick <-chan time.Time, stop <-chan struct{}, count func() int64, report func(int64)) int64 {
	var last int64
	for {
		select {
		case <-stop:
			if n := count(); n != last {
				last = n
				report(n)
			}
			return last
		case <-tick:
			if n := count(); n != last {
				last = n
				report(n)
			}
		}
	}
}

// filesMessage is n files, with thousands grouped: "12,000 files".
func filesMessage(n int64) string {
	if n == 1 {
		return "1 file"
	}
	digits := strconv.FormatInt(n, 10)
	out := make([]byte, 0, len(digits)+len(digits)/3+6)
	for i := range len(digits) {
		if i > 0 && (len(digits)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, digits[i])
	}
	return string(out) + " files"
}
