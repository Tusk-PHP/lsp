package lsp

import (
	"encoding/json"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Tusk-PHP/lsp/internal/diagnostics"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const brokenPHP = "<?php\nfunction broken($name {\n    return $name;\n}\n"

func pullingClient() map[string]interface{} {
	return map[string]interface{}{
		"textDocument": map[string]interface{}{"diagnostic": map[string]interface{}{}},
		"workspace":    map[string]interface{}{"diagnostics": map[string]interface{}{"refreshSupport": true}},
	}
}

type pulledReport struct {
	Kind     string
	ResultID string
	Items    []map[string]interface{}
}

func reportOf(t *testing.T, resp map[string]interface{}) pulledReport {
	t.Helper()
	raw, _ := json.Marshal(resp["result"])
	var report pulledReport
	if err := json.Unmarshal(raw, &report); err != nil || resp["error"] != nil {
		t.Fatalf("a pull is answered with a report, got %v", resp)
	}
	return report
}

func (h *lspHarness) sendPull(uri, previous string) int {
	params := map[string]interface{}{"textDocument": map[string]interface{}{"uri": uri}}
	if previous != "" {
		params["previousResultId"] = previous
	}
	return h.send("textDocument/diagnostic", params)
}

func (h *lspHarness) pull(uri, previous string) pulledReport {
	h.t.Helper()
	return reportOf(h.t, h.readResponse(h.sendPull(uri, previous)))
}

func (h *lspHarness) edit(uri string, version int, text string) {
	h.notify("textDocument/didChange", map[string]interface{}{
		"textDocument":   map[string]interface{}{"uri": uri, "version": version},
		"contentChanges": []map[string]interface{}{{"text": text}},
	})
}

// expectNoPushes fails if the server pushed diagnostics so far.
func (h *lspHarness) expectNoPushes() {
	h.t.Helper()
	for {
		select {
		case msg := <-h.notes:
			if msg["method"] == "textDocument/publishDiagnostics" {
				h.t.Fatalf("a client that pulls was pushed %v", msg["params"])
			}
		default:
			return
		}
	}
}

// refreshesWithin counts the refreshes asked for in the next period.
func (h *lspHarness) refreshesWithin(period time.Duration) int {
	n := 0
	for deadline := time.After(period); ; {
		select {
		case msg := <-h.responses:
			if msg["method"] == "workspace/diagnostic/refresh" {
				n++
			}
		case <-deadline:
			return n
		}
	}
}

func codesOf(items []map[string]interface{}) []string {
	codes := make([]string, 0, len(items))
	for _, item := range items {
		code, _ := item["code"].(string)
		codes = append(codes, code)
	}
	return codes
}

func TestPullIsAdvertisedOnlyToAClientItCanTellToPullAgain(t *testing.T) {
	t.Parallel()
	pulls := pullingClient()
	noRefresh := maps.Clone(pulls)
	delete(noRefresh, "workspace")
	noPull := maps.Clone(pulls)
	delete(noPull, "textDocument")
	for name, c := range map[string]struct {
		capabilities map[string]interface{}
		want         any
	}{
		"pulls and refreshes": {pulls, map[string]interface{}{"interFileDependencies": false, "workspaceDiagnostics": false}},
		"without refresh":     {noRefresh, nil},
		"without pull":        {noPull, nil},
	} {
		h := newHarness(t)
		resp := h.readResponse(h.send("initialize", map[string]interface{}{"rootUri": symbols.PathToURI(t.TempDir()), "capabilities": c.capabilities}))
		got := resp["result"].(map[string]interface{})["capabilities"].(map[string]interface{})["diagnosticProvider"]
		if gotJSON, wantJSON := marshalled(got), marshalled(c.want); gotJSON != wantJSON {
			t.Errorf("%s: diagnosticProvider is %s, want %s", name, gotJSON, wantJSON)
		}
		h.close()
	}
}

func marshalled(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

func TestAPullAnswersWhatAPushWouldAndNothingIsPushed(t *testing.T) {
	t.Parallel()
	files := map[string]string{"app/composer.json": "{}", "app/src/a.php": brokenPHP}
	pushed, dir := startFolders(t, files, map[string]interface{}{}, "app")
	want := pushed.awaitDiagnostics(pushed.open(filepath.Join(dir, "app/src/a.php"), brokenPHP), anyDiagnostics)

	h, dir := startFolders(t, files, pullingClient(), "app")
	uri := h.open(filepath.Join(dir, "app/src/a.php"), brokenPHP)
	report := h.pull(uri, "")
	if report.Kind != "full" || len(want) == 0 || marshalled(report.Items) != marshalled(want) {
		t.Errorf("a pull answers %+v, want what is pushed to other clients, %v", report, want)
	}
	h.edit(uri, 2, "<?php\nnew Missing();\n")
	if got := codesOf(h.pull(uri, report.ResultID).Items); !slices.Contains(got, "unknown-class") {
		t.Errorf("a pull after an edit answers for the new text, got %v", got)
	}
	h.expectNoPushes()
}

func TestAnUnchangedReportNeedsTheSameTextAndTheSameFindings(t *testing.T) {
	t.Parallel()
	use := "<?php\nmake(1);\n"
	h, dir := startFolders(t, map[string]string{"app/a.php": "<?php\nfunction make(int $id) {}\n", "app/b.php": use}, pullingClient(), "app")
	a, b := h.open(filepath.Join(dir, "app/a.php"), "<?php\nfunction make(int $id) {}\n"), h.open(filepath.Join(dir, "app/b.php"), use)

	clean := h.pull(b, "")
	if clean.Kind != "full" || clean.ResultID == "" || clean.Items == nil || len(clean.Items) != 0 {
		t.Fatalf("a clean file is a full report with an empty list and an id, got %+v", clean)
	}
	if again := h.pull(b, clean.ResultID); again.Kind != "unchanged" || again.ResultID != clean.ResultID {
		t.Errorf("a file whose findings are the same answers unchanged, got %+v", again)
	}
	if other := h.pull(b, "someone else's"); other.Kind != "full" {
		t.Errorf("an id the findings don't have gets them all, got %+v", other)
	}

	// Another file's edit changes b's findings, without a change to b.
	h.edit(a, 2, "<?php\nfunction make(int $id, int $other) {}\n")
	mismatch := h.pull(b, clean.ResultID)
	if mismatch.Kind != "full" || !slices.Contains(codesOf(mismatch.Items), "argument-count-mismatch") {
		t.Errorf("findings another file changed are sent again, got %+v", mismatch)
	}

	// An editor's marks collapse when the text under them is edited, so the
	// same findings in an edited text are sent again.
	h.edit(b, 2, "<?php\n")
	h.edit(b, 3, use)
	if edited := h.pull(b, mismatch.ResultID); edited.Kind != "full" || len(edited.Items) == 0 {
		t.Errorf("an edited file's findings are sent again though they are the same, got %+v", edited)
	}
}

func TestEveryDocumentGetsAReport(t *testing.T) {
	t.Parallel()
	h, dir := startFolders(t, map[string]string{
		"app/artisan": "", "app/composer.json": `{"require": {"laravel/framework": "^11.0"}}`, "app/.tusk-php.json": `{"framework": "laravel"}`,
		"off/.tusk-php.json": `{"diagnosticsEnabled": false}`,
	}, pullingClient(), "app", "off")
	view := h.open(filepath.Join(dir, "app/resources/views/home.blade.php"), "@if (true)\n<p>x</p>\n")
	if report := h.pull(view, ""); report.Kind != "full" || len(report.Items) == 0 {
		t.Errorf("a Blade view is checked, got %+v", report)
	}
	for name, uri := range map[string]string{
		"a Twig template":               h.open(filepath.Join(dir, "app/templates/home.html.twig"), "{{ x"),
		"a YAML file":                   h.open(filepath.Join(dir, "app/config/services.yaml"), "a: [\n"),
		"composer.json":                 h.open(filepath.Join(dir, "app/composer.json"), "{"),
		"a file with diagnostics off":   h.open(filepath.Join(dir, "off/a.php"), brokenPHP),
		"a file that isn't open":        symbols.PathToURI(filepath.Join(dir, "app/gone.php")),
		"a document that isn't on disk": "untitled:Untitled-1",
	} {
		if report := h.pull(uri, ""); report.Kind != "full" || report.Items == nil || len(report.Items) != 0 {
			t.Errorf("%s has an empty report, got %+v", name, report)
		}
	}
	resp := h.readResponse(h.send("textDocument/diagnostic", "not params"))
	if errorCode(resp) != float64(codeInvalidParams) {
		t.Errorf("a pull without params is rejected, got %v", resp)
	}
}

func TestAPullBeforeIndexingAnswersAtOnceAndIsAskedForAgain(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	h := newHarness(t)
	defer h.close()
	h.nextID = 1000
	h.readResponse(h.send("initialize", map[string]interface{}{"rootUri": symbols.PathToURI(root), "capabilities": pullingClient()}))
	uri := h.open(filepath.Join(root, "a.php"), "<?php\nnew Missing();\n")
	early := h.pull(uri, "")
	if slices.Contains(codesOf(early.Items), "unknown-class") {
		t.Errorf("a class can't be called unknown before the folder is indexed, got %+v", early)
	}
	h.notify("initialized", map[string]interface{}{})
	h.readServerRequest("workspace/diagnostic/refresh")
	if ready := h.pull(uri, early.ResultID); !slices.Contains(codesOf(ready.Items), "unknown-class") {
		t.Errorf("once indexed, the pull answers with every rule, got %+v", ready)
	}
	h.expectNoPushes()
}

func TestAnEditIsFollowedByARefreshOnlyWhenItChangesWhatOtherOpenFilesRead(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		text := "<?php\nfunction make(int $id) {\n    return $id;\n}\n"
		h, dir := startFolders(t, map[string]string{"app/a.php": text}, pullingClient(), "app")
		h.refreshesWithin(4 * diagnosticsRefreshDelay)
		a := h.open(filepath.Join(dir, "app/a.php"), text)
		signature := strings.Replace(text, "int $id", "int $id, int $other", 1)
		h.edit(a, 2, signature)
		if n := h.refreshesWithin(3 * defaultDiagnosticsDelay); n != 0 {
			t.Errorf("no other file is open, so the client is asked %d times to pull again, want none", n)
		}
		h.open(filepath.Join(dir, "app/b.php"), "<?php\nmake(1);\n")
		h.edit(a, 3, strings.Replace(signature, "return $id;", "return $id * 2;", 1))
		if n := h.refreshesWithin(3 * defaultDiagnosticsDelay); n != 0 {
			t.Errorf("a body-only edit asks %d times to pull again, want none", n)
		}
		h.edit(a, 4, text)
		h.readServerRequest("workspace/diagnostic/refresh")
	})
}

func TestARunOfChangesAsksForOneRefresh(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		out := &lockedBuffer{}
		s := newServerWithWorkspace(t, out)
		s.clientPullsDiagnostics = true
		for range 20 {
			s.publishDiagnostics(s.openDocument("file:///a.php", 1, brokenPHP))
		}
		refreshes := func() int { return strings.Count(out.String(), "workspace/diagnostic/refresh") }
		waitFor(t, "a refresh", func() bool { return refreshes() == 1 })
		time.Sleep(3 * diagnosticsRefreshDelay)
		if n := refreshes(); n != 1 {
			t.Errorf("20 changes in a row ask for %d refreshes, want 1", n)
		}
		s.publishDiagnostics(s.openDocument("file:///a.php", 2, brokenPHP))
		waitFor(t, "a later change's refresh", func() bool { return refreshes() == 2 })
		if strings.Contains(out.String(), "publishDiagnostics") {
			t.Errorf("a client that pulls gets no pushes, got %s", out.String())
		}
	})
}

// toolFindings stands in for PHPStan: its finding is there once a save has
// run it.
type toolFindings struct {
	fileAnalysis
	ran chan struct{}
}

func (a *toolFindings) RunTools(uri, filePath string) bool {
	close(a.ran)
	return true
}

func (a *toolFindings) Analyze(uri, source string) []diagnostics.Diagnostic {
	select {
	case <-a.ran:
		return []diagnostics.Diagnostic{{Source: "phpstan", Code: "argument.type", Message: "wrong"}}
	default:
		return nil
	}
}

func TestFindingsOfASaveReachAClientThatPulls(t *testing.T) {
	t.Parallel()
	h, dir := startFolders(t, map[string]string{"app/a.php": "<?php\n"}, pullingClient(), "app")
	f := h.server.mainFolder()
	f.analysis = &toolFindings{fileAnalysis: f.analysis, ran: make(chan struct{})}
	h.refreshesWithin(4 * diagnosticsRefreshDelay)
	uri := h.open(filepath.Join(dir, "app/a.php"), "<?php\n")
	before := h.pull(uri, "")
	h.notify("textDocument/didSave", map[string]interface{}{"textDocument": map[string]interface{}{"uri": uri}})
	h.readServerRequest("workspace/diagnostic/refresh")
	if after := h.pull(uri, before.ResultID); !slices.Contains(codesOf(after.Items), "argument.type") {
		t.Errorf("a pull after a save has PHPStan's findings, got %+v", after)
	}
	h.expectNoPushes()
}

func TestTurningDiagnosticsOffClearsAClientThatPulls(t *testing.T) {
	t.Parallel()
	h, dir := startFolders(t, map[string]string{"app/a.php": brokenPHP}, pullingClient(), "app")
	h.refreshesWithin(4 * diagnosticsRefreshDelay)
	uri := h.open(filepath.Join(dir, "app/a.php"), brokenPHP)
	on := h.pull(uri, "")
	h.notify("workspace/didChangeConfiguration", map[string]interface{}{"settings": map[string]interface{}{"diagnosticsEnabled": false}})
	h.readServerRequest("workspace/diagnostic/refresh")
	if off := h.pull(uri, on.ResultID); len(on.Items) == 0 || off.Kind != "full" || len(off.Items) != 0 {
		t.Errorf("turning diagnostics off leaves an empty report, got %+v then %+v", on, off)
	}
}

func TestAPullAnswersFromTheFolderOfItsFile(t *testing.T) {
	t.Parallel()
	use := "<?php\nmake(1);\n"
	h, dir := startFolders(t, map[string]string{
		"shop/make.php": "<?php\nfunction make(int $id) {}\n",
		"blog/make.php": "<?php\nfunction make(int $id, int $other) {}\n",
	}, pullingClient(), "shop", "blog")
	shop, blog := h.open(filepath.Join(dir, "shop/use.php"), use), h.open(filepath.Join(dir, "blog/use.php"), use)
	fromShop, fromBlog := h.pull(shop, ""), h.pull(blog, "")
	if len(fromShop.Items) != 0 || !slices.Contains(codesOf(fromBlog.Items), "argument-count-mismatch") {
		t.Fatalf("each file is checked against its own folder, got %+v and %+v", fromShop, fromBlog)
	}

	// Once blog is closed, shop answers for its file, which the client has to
	// be told.
	h.refreshesWithin(4 * diagnosticsRefreshDelay)
	h.changeFolders(nil, workspaceFolders(filepath.Join(dir, "blog")))
	h.readServerRequest("workspace/diagnostic/refresh")
	if moved := h.pull(blog, fromBlog.ResultID); moved.Kind != "full" || slices.Contains(codesOf(moved.Items), "argument-count-mismatch") {
		t.Errorf("a closed folder doesn't answer any more, got %+v", moved)
	}
	h.expectNoPushes()
}

// pullOn starts a pull on a server whose messages the test handles itself.
func pullOn(t *testing.T, s *Server, id, uri string) {
	t.Helper()
	raw := json.RawMessage(id)
	s.handleMessage(&jsonRPCMessage{ID: &raw, Method: "textDocument/diagnostic", Params: mustMarshal(t, map[string]any{"textDocument": map[string]any{"uri": uri}})})
}

func mustMarshal(t testing.TB, v any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func pullingSlowServer(t *testing.T, slots int) (*Server, *lockedBuffer, chan struct{}, func() []string) {
	t.Helper()
	s, out, release, slow := boundedSlowDiagnosticsServer(t, slots)
	s.clientPullsDiagnostics = true
	return s, out, release, slow.analyzed
}

func TestAnEditDuringAPullIsAnsweredForTheNewText(t *testing.T) {
	t.Parallel()
	s, out, release, analyzed := pullingSlowServer(t, 1)
	uri := "file:///a.php"
	s.openDocument(uri, 1, "<?php\n")
	pullOn(t, s, "7", uri)
	waitFor(t, "the pull's pass", func() bool { return len(analyzed()) == 1 })
	s.handleMessage(didChangeMessage(t, uri, 2, brokenPHP))
	close(release)
	waitFor(t, "the answer", func() bool { return strings.Contains(out.String(), `"id":7`) })
	if got := analyzed(); !slices.Equal(got, []string{"<?php\n", brokenPHP}) || !strings.Contains(out.String(), "syntax-error") {
		t.Errorf("a pull overtaken by an edit is worked out again, analyzed %q and answered %s", got, out.String())
	}
}

func TestAPullWaitsForTypingToPause(t *testing.T) {
	t.Parallel()
	s, out, release, analyzed := pullingSlowServer(t, 1)
	close(release)
	s.diagDebounce.delay = time.Hour
	uri := "file:///a.php"
	s.openDocument(uri, 1, "<?php\n")
	pullOn(t, s, "7", uri)
	waitFor(t, "a pull before any edit, which waits for nothing", func() bool { return strings.Contains(out.String(), `"id":7`) })

	s.handleMessage(didChangeMessage(t, uri, 2, brokenPHP))
	pullOn(t, s, "8", uri)
	time.Sleep(50 * time.Millisecond)
	if got := analyzed(); len(got) != 1 {
		t.Errorf("a file being edited isn't analyzed until it pauses, got %q", got)
	}
	s.handleMessage(&jsonRPCMessage{Method: "$/cancelRequest", Params: json.RawMessage(`{"id":8}`)})
	waitFor(t, "the cancelled pull's answer", func() bool { return strings.Contains(out.String(), "-32800") })
	if got := analyzed(); len(got) != 1 {
		t.Errorf("a pull cancelled while it waits analyzes nothing, got %q", got)
	}

	s.handleMessage(&jsonRPCMessage{Method: "textDocument/didClose", Params: mustMarshal(t, map[string]any{"textDocument": map[string]any{"uri": uri}})})
	if len(s.diagDebounce.edited) != 0 {
		t.Errorf("closing a document forgets when it was edited, left %v", s.diagDebounce.edited)
	}
}

func TestAPullWaitingForASlotIsCancelled(t *testing.T) {
	t.Parallel()
	s, out, release, analyzed := pullingSlowServer(t, 1)
	defer close(release)
	s.openDocument("file:///busy.php", 1, "<?php\n// busy\n")
	s.openDocument("file:///a.php", 1, "<?php\n")
	pullOn(t, s, "7", "file:///busy.php")
	waitFor(t, "the busy pass", func() bool { return len(analyzed()) == 1 })
	pullOn(t, s, "8", "file:///a.php")
	time.Sleep(50 * time.Millisecond) // it is queued for the slot by now
	s.handleMessage(&jsonRPCMessage{Method: "$/cancelRequest", Params: json.RawMessage(`{"id":8}`)})
	waitFor(t, "the cancelled pull's answer", func() bool { return strings.Contains(out.String(), "-32800") })
	if got := analyzed(); len(got) != 1 {
		t.Errorf("a pull cancelled in the queue analyzes nothing, got %q", got)
	}
}

func BenchmarkPullDiagnostics(b *testing.B) {
	s := newServerWithWorkspace(b, io.Discard)
	doc := s.openDocument("file:///big.php", 1, largeClass(900))
	_, id := s.pulledDiagnostics(b.Context(), doc.URI)
	b.ReportAllocs()
	for b.Loop() {
		if _, again := s.pulledDiagnostics(b.Context(), doc.URI); again != id {
			b.Fatal("the same text has the same findings")
		}
	}
}
