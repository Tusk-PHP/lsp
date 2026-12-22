package lsp

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func refreshingLensClient() map[string]interface{} {
	return map[string]interface{}{"workspace": map[string]interface{}{"codeLens": map[string]interface{}{"refreshSupport": true}}}
}

func codeLenses(t *testing.T, h *lspHarness, uri string) []protocol.CodeLens {
	t.Helper()
	resp := h.readResponse(h.send("textDocument/codeLens", map[string]interface{}{"textDocument": map[string]interface{}{"uri": uri}}))
	list, ok := resp["result"].([]interface{})
	if !ok {
		t.Fatalf("codeLens answers a list, got %v", resp)
	}
	raw, _ := json.Marshal(list)
	var lenses []protocol.CodeLens
	if err := json.Unmarshal(raw, &lenses); err != nil {
		t.Fatal(err)
	}
	return lenses
}

func resolveLens(t *testing.T, h *lspHarness, lens protocol.CodeLens) protocol.CodeLens {
	t.Helper()
	resp := h.readResponse(h.send("codeLens/resolve", lens))
	raw, _ := json.Marshal(resp["result"])
	var resolved protocol.CodeLens
	if err := json.Unmarshal(raw, &resolved); err != nil || resolved.Command == nil {
		t.Fatalf("a resolved lens has a command, got %v (%v)", resp, err)
	}
	return resolved
}

func lensOn(t *testing.T, h *lspHarness, uri, fqn string, implementations bool) protocol.CodeLens {
	t.Helper()
	for _, lens := range codeLenses(t, h, uri) {
		if lens.Data.FQN == fqn && lens.Data.Implementations == implementations {
			return lens
		}
	}
	t.Fatalf("no lens on %s (implementations: %v)", fqn, implementations)
	return protocol.CodeLens{}
}

const lensProbe = "<?php\nnamespace App;\n/* é */ interface Port { public function open(): void; }\n" +
	"class Tcp implements Port { public function open(): void {} }\nfunction dial(Port $p) { /* é */ $p->open(); }\n"

func TestCodeLensThroughTheServer(t *testing.T) {
	t.Parallel()
	h, root := startWatchedProject(t, map[string]string{"composer.json": `{}`, "app/Port.php": lensProbe}, map[string]interface{}{}, nil)
	uri := symbols.PathToURI(filepath.Join(root, "app/Port.php"))
	openDocument(h, uri, lensProbe)

	lens := lensOn(t, h, uri, `App\Port::open`, false)
	if lens.Range.Start != (protocol.Position{Line: 2, Character: 41}) || lens.Command != nil {
		t.Errorf("the lens is on the method's name in UTF-16 columns, unresolved: %+v", lens)
	}
	lens = resolveLens(t, h, lens)
	if lens.Command.Title != "1 reference" || lens.Command.Command != protocol.ClientCommandShowReferences || len(lens.Command.Arguments) != 3 {
		t.Fatalf("resolved: %+v", lens.Command)
	}
	var at string
	var pos protocol.Position
	var locs []protocol.Location
	for i, target := range []any{&at, &pos, &locs} {
		if err := json.Unmarshal(lens.Command.Arguments[i], target); err != nil {
			t.Fatal(err)
		}
	}
	if at != uri || pos != lens.Range.Start {
		t.Errorf("the command shows the references at the lens, got %s %v", at, pos)
	}
	if want := (protocol.Position{Line: 4, Character: 37}); len(locs) != 1 || locs[0].URI != uri || locs[0].Range.Start != want {
		t.Errorf("locations %+v, want one at %v", locs, want)
	}

	if got := resolveLens(t, h, lensOn(t, h, uri, `App\Port`, true)).Command; got.Title != "1 implementation" {
		t.Errorf("Tcp implements Port: %+v", got)
	}
	if got := resolveLens(t, h, lensOn(t, h, uri, `App\dial`, false)).Command; got.Title != "0 references" || got.Command != "" {
		t.Errorf("with nothing to show the lens is only text: %+v", got)
	}
	if got := lensTitle(2, false) + ", " + lensTitle(0, true); got != "2 references, 0 implementations" {
		t.Errorf("titles: %s", got)
	}

	for _, method := range []string{"textDocument/codeLens", "codeLens/resolve"} {
		assertInvalidParams(t, h.readResponse(h.send(method, "not an object")), method)
	}
}

func TestCodeLensIsEmptyOutsidePHPFiles(t *testing.T) {
	t.Parallel()
	h, root := startWatchedProject(t, map[string]string{"composer.json": `{}`}, map[string]interface{}{}, nil)
	for name, text := range map[string]string{"composer.json": `{}`, "resources/views/home.blade.php": "@php function f() {} @endphp"} {
		uri := symbols.PathToURI(filepath.Join(root, name))
		openDocument(h, uri, text)
		if got := codeLenses(t, h, uri); len(got) != 0 {
			t.Errorf("%s has no lenses, got %+v", name, got)
		}
	}
}

func TestCodeLensRefreshesAfterReindexingAndFollowsTheSetting(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		// The PHP version is given: one read from the php on PATH is unknown while
		// that php is slow to answer, and learning it later refreshes the lenses too.
		h, root := startWatchedProject(t, map[string]string{"composer.json": `{"require": {"php": "^8.1"}}`, "app/Port.php": lensProbe}, refreshingLensClient(), nil)
		uri := symbols.PathToURI(filepath.Join(root, "app/Port.php"))
		openDocument(h, uri, lensProbe)
		h.readServerRequest("workspace/codeLens/refresh") // once startup's indexing is done

		writeProjectFiles(t, root, map[string]string{"app/Use.php": "<?php\nnamespace App;\ndial(new Tcp());\n"})
		notifyWatched(h, root, "app/Use.php")
		h.readServerRequest("workspace/codeLens/refresh")
		if got := resolveLens(t, h, lensOn(t, h, uri, `App\dial`, false)).Command.Title; got != "1 reference" {
			t.Errorf("after the refresh the new file counts: %s", got)
		}

		settings := func(enabled bool) map[string]interface{} {
			return map[string]interface{}{"settings": map[string]interface{}{"codeLens": map[string]interface{}{"enabled": enabled}}}
		}
		h.notify("workspace/didChangeConfiguration", settings(false))
		h.readServerRequest("workspace/codeLens/refresh")
		if got := codeLenses(t, h, uri); len(got) != 0 {
			t.Errorf("turned off, a file has no lenses, got %+v", got)
		}
		h.notify("workspace/didChangeConfiguration", settings(true))
		h.readServerRequest("workspace/codeLens/refresh")
		if got := codeLenses(t, h, uri); len(got) == 0 {
			t.Error("turned on again, the lenses are back")
		}
	})
}

func TestCodeLensRefreshIsOnlySentToClientsThatTakeIt(t *testing.T) {
	t.Parallel()
	h, _ := startWatchedProject(t, map[string]string{"composer.json": `{}`}, map[string]interface{}{}, nil)
	h.await("indexing", h.server.mainFolder().settled)
	h.server.refreshCodeLenses()
	h.expectOnlyProbe()
}

func TestCodeLensResolveIsCancelledWhileItWaits(t *testing.T) {
	t.Parallel()
	h, _ := startWatchedProject(t, map[string]string{"composer.json": `{}`}, map[string]interface{}{}, nil)
	h.await("indexing", h.server.mainFolder().settled)
	h.server.lensSlot <- struct{}{} // another lens is being resolved
	id := h.send("codeLens/resolve", protocol.CodeLens{Data: protocol.CodeLensData{FQN: `App\Port`}})
	h.notify("$/cancelRequest", map[string]interface{}{"id": id})
	if resp := h.readResponse(id); errorCode(resp) != float64(codeRequestCancelled) {
		t.Errorf("a cancelled lens is answered RequestCancelled, got %v", resp)
	}
}

// Lenses are resolved one at a time, once the workspace is indexed, and a
// cancelled one stops waiting for either.
func TestCodeLensResolveWaitsItsTurn(t *testing.T) {
	t.Parallel()
	s := NewServer(nil, nil, nil)
	f := newFolder("")
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ok := s.lensTurn(cancelled, f); ok {
		t.Error("a cancelled lens doesn't wait for indexing")
	}
	turn := make(chan func(), 1)
	go func() {
		done, _ := s.lensTurn(context.Background(), f)
		turn <- done
	}()
	select {
	case <-turn:
		t.Fatal("a lens is resolved before the workspace is indexed")
	case <-time.After(20 * time.Millisecond):
	}
	close(f.indexed)
	done := <-turn
	if _, ok := s.lensTurn(cancelled, f); ok {
		t.Error("a cancelled lens doesn't wait for the one being resolved")
	}
	done()
	if done, ok := s.lensTurn(context.Background(), f); !ok {
		t.Error("the turn passes on")
	} else {
		done()
	}
}
