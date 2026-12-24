package lsp

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const savedFindingsText = "<?php\nfunction f(\\DateTime $d): string {\n    strlen(1);\n    return $d?->format('Y');\n}\n"

// heldTools holds back the end of each tool run until the test releases it,
// as a slow PHPStan would.
type heldTools struct {
	fileAnalysis
	started, release chan struct{}
}

func (a *heldTools) RunTools(uri, filePath string) bool {
	latest := a.fileAnalysis.RunTools(uri, filePath)
	a.started <- struct{}{}
	<-a.release
	return latest
}

type savedFindingsProject struct {
	*lspHarness
	t         *testing.T
	uri, path string
	pulls     bool
	version   int
	tools     *heldTools
}

func newSavedFindingsProject(t *testing.T, pulls bool) *savedFindingsProject {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake PHPStan is a shell script")
	}
	root := t.TempDir()
	path := filepath.Join(root, "a.php")
	phpstan := filepath.Join(root, "phpstan")
	script := "#!/bin/sh\ncat <<'JSON'\n" + `{"files": {"` + path + `": {"errors": 1, "messages": [{"message": "Parameter #1 expects string", "line": 3, "identifier": "argument.type"}]}}}` + "\nJSON\nexit 1\n"
	if err := os.WriteFile(phpstan, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	capabilities := map[string]interface{}{}
	if pulls {
		capabilities = pullingClient()
	}
	h, _ := startWatchedProjectIn(t, root, map[string]string{"composer.json": "{}", "a.php": savedFindingsText}, capabilities,
		map[string]interface{}{"phpstanEnabled": true, "phpstanPath": phpstan, "pintEnabled": false})
	h.await("indexing", h.server.mainFolder().settled)
	f := h.server.mainFolder()
	p := &savedFindingsProject{lspHarness: h, t: t, uri: symbols.PathToURI(path), path: path, pulls: pulls}
	p.tools = &heldTools{fileAnalysis: f.analysis, started: make(chan struct{}, 1), release: make(chan struct{}, 1)}
	f.analysis = p.tools
	p.reopen(savedFindingsText)
	return p
}

func (p *savedFindingsProject) reopen(text string) {
	p.version = 1
	p.open(p.path, text)
}

func (p *savedFindingsProject) typed(text string) {
	p.version++
	p.edit(p.uri, p.version, text)
}

func (p *savedFindingsProject) startSave() {
	p.notify("textDocument/didSave", map[string]interface{}{"textDocument": map[string]interface{}{"uri": p.uri}})
	p.await("the external tools", p.tools.started)
}

func (p *savedFindingsProject) save(text string) {
	p.t.Helper()
	if err := os.WriteFile(p.path, []byte(text), 0o644); err != nil {
		p.t.Fatal(err)
	}
	p.startSave()
	p.tools.release <- struct{}{}
}

// expect waits until the client has exactly the on-save findings want, each
// as code:line.
func (p *savedFindingsProject) expect(when string, want ...string) {
	p.t.Helper()
	saved := func(diags []map[string]interface{}) []string {
		var got []string
		for _, d := range diags {
			if d["code"] == "argument.type" || d["code"] == "redundant-nullsafe" {
				start := d["range"].(map[string]interface{})["start"].(map[string]interface{})
				got = append(got, fmt.Sprintf("%v:%v", d["code"], start["line"]))
			}
		}
		slices.Sort(got)
		return got
	}
	if !p.pulls {
		p.awaitDiagnostics(p.uri, func(diags []map[string]interface{}) bool { return slices.Equal(saved(diags), want) })
		return
	}
	var got []string
	waitFor(p.t, when, func() bool {
		got = saved(p.pull(p.uri, "").Items)
		return slices.Equal(got, want)
	})
}

func eachClient(t *testing.T, test func(t *testing.T, p *savedFindingsProject)) {
	for name, pulls := range map[string]bool{"push": false, "pull": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			test(t, newSavedFindingsProject(t, pulls))
		})
	}
}

func TestSavedFindingsFollowTheirCodeThroughEdits(t *testing.T) {
	t.Parallel()
	eachClient(t, func(t *testing.T, p *savedFindingsProject) {
		p.save(savedFindingsText)
		p.expect("saved", "argument.type:2", "redundant-nullsafe:3")
		p.typed(strings.Replace(savedFindingsText, "    strlen(1);\n", "", 1))
		p.expect("PHPStan's line deleted", "redundant-nullsafe:2")
		p.typed(savedFindingsText)
		p.expect("undone", "argument.type:2", "redundant-nullsafe:3")
		p.typed(strings.Replace(savedFindingsText, "?->", "->", 1))
		p.expect("the rule's line edited", "argument.type:2")
		moved := strings.Replace(savedFindingsText, "<?php\n", "<?php\n\n", 1)
		p.typed(moved)
		p.expect("typed above", "argument.type:3", "redundant-nullsafe:4")
		// The fake PHPStan always reports line 3, so its finding moves there.
		p.save(moved)
		p.expect("saved again", "argument.type:2", "redundant-nullsafe:4")
	})
}

func TestAReopenedFileShowsNoFindingsOfItsLastSave(t *testing.T) {
	t.Parallel()
	eachClient(t, func(t *testing.T, p *savedFindingsProject) {
		p.save(savedFindingsText)
		p.expect("saved", "argument.type:2", "redundant-nullsafe:3")
		p.closeDocument(p.uri)
		p.reopen(savedFindingsText)
		p.expect("reopened")
	})
}

func TestToolsThatEndAfterAnEditReportOnlyWhatIsStillThere(t *testing.T) {
	t.Parallel()
	eachClient(t, func(t *testing.T, p *savedFindingsProject) {
		p.startSave()
		p.typed("<?php\nfunction f(\\DateTime $d): string {\n    return $d->format('Y');\n}\n")
		waitFor(t, "the edit", func() bool { return !strings.Contains(p.server.getDocument(p.uri), "strlen") })
		p.tools.release <- struct{}{}
		waitFor(t, "the on-save rules", func() bool { return p.savedFor(savedFindingsText) })
		p.expect("edited during the run")
		p.typed(savedFindingsText)
		p.expect("undone to the saved text", "argument.type:2", "redundant-nullsafe:3")
	})
}

// savedFor reports whether both findings are there for text, asking the
// analysis itself, past the client.
func (p *savedFindingsProject) savedFor(text string) bool {
	codes := map[string]bool{}
	for _, d := range p.tools.Analyze(p.uri, text) {
		codes[d.Code] = true
	}
	return codes["argument.type"] && codes["redundant-nullsafe"]
}

// duringSaveRules runs during, once, while the on-save rules run.
type duringSaveRules struct {
	fileAnalysis
	during func()
	calls  []string
}

func (a *duringSaveRules) Saved(uri, source string) {
	a.calls = append(a.calls, "saved "+source)
	if during := a.during; during != nil {
		a.during = nil
		during()
	}
}

func (a *duringSaveRules) Closed(uri string) { a.calls = append(a.calls, "closed") }

func TestSaveRulesEndWithTheLatestSave(t *testing.T) {
	t.Parallel()
	uri := "file:///a.php"
	for _, tc := range []struct {
		name   string
		during func(s *Server)
		want   []string
	}{
		{"nothing", func(s *Server) {}, []string{"saved one"}},
		{"another save", func(s *Server) { s.docs.Save(uri, "two") }, []string{"saved one", "saved two"}},
		{"a close", func(s *Server) { s.docs.Close(uri) }, []string{"saved one", "closed"}},
		{"a close and reopen", func(s *Server) { s.docs.Close(uri); s.docs.Open(uri, 1, "one", false) }, []string{"saved one", "closed"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := serverWithFolders(t, &lockedBuffer{}, t.TempDir())
			a := &duringSaveRules{during: func() { tc.during(s) }}
			f := s.mainFolder()
			f.analysis = a
			s.docs.Open(uri, 1, "one", false)
			s.runSaveRules(f, uri)
			if len(a.calls) != 0 {
				t.Fatalf("a document not saved since it was opened has nothing to check, got %q", a.calls)
			}
			s.docs.MarkSaved(uri)
			s.runSaveRules(f, uri)
			if !slices.Equal(a.calls, tc.want) {
				t.Errorf("got %q, want %q", a.calls, tc.want)
			}
		})
	}
}
