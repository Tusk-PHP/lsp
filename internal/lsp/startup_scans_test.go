package lsp

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	frameworklaravel "github.com/Tusk-PHP/lsp/internal/framework/laravel"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	phpparser "github.com/Tusk-PHP/parser/parser"
)

func (h *lspHarness) change(uri, text string) {
	h.notify("textDocument/didChange", map[string]interface{}{
		"textDocument":   map[string]interface{}{"uri": uri, "version": 2},
		"contentChanges": []map[string]interface{}{{"text": text}},
	})
}

func (h *lspHarness) closeDocument(uri string) {
	h.notify("textDocument/didClose", map[string]interface{}{"textDocument": map[string]interface{}{"uri": uri}})
}

// An unsaved provider opened before the workspace is scanned gives its
// abilities, not the disk's, until it is closed.
func TestAbilitiesOfAProviderUnsavedBeforeTheStartupScan(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		view := "@can('')\n@endcan\n"
		h, viewURI, providerPath := unindexedAuthWorkspace(t, view)
		defer h.close()
		uri := h.open(providerPath, authLSPProvider)
		h.change(uri, strings.Replace(authLSPProvider, "view-dashboard", "manage-team", 1))
		h.notify("initialized", map[string]interface{}{})
		synctest.Wait()
		h.notify("textDocument/didOpen", map[string]interface{}{
			"textDocument": map[string]interface{}{"uri": viewURI, "languageId": "blade", "version": 1, "text": view},
		})

		at := posOf(t, view, "@can('", len("@can('"))
		labels, _ := completionLabels(t, h, viewURI, at)
		if !slices.Contains(labels, "manage-team") || slices.Contains(labels, "view-dashboard") {
			t.Errorf("after the scan the abilities are the unsaved provider's: %v", labels)
		}
		h.closeDocument(uri)
		time.Sleep(time.Second)
		synctest.Wait()
		labels, _ = completionLabels(t, h, viewURI, at)
		if slices.Contains(labels, "manage-team") || !slices.Contains(labels, "view-dashboard") {
			t.Errorf("once closed the abilities are the file's: %v", labels)
		}
	})
}

// While the scan is held up, the server takes what happens to the provider.
// The scan undoes neither that nor what happened before it.
func TestTheStartupScanUndoesNoChangeToAProvider(t *testing.T) {
	t.Parallel()
	edited := strings.Replace(authLSPProvider, "view-dashboard", "manage-team", 1)
	for name, c := range map[string]struct {
		before, during func(t *testing.T, h *lspHarness, uri, path string)
		want           string
	}{
		"unsaved before": {before: func(t *testing.T, h *lspHarness, uri, path string) {
			h.open(path, authLSPProvider)
			h.change(uri, edited)
		}, want: "manage-team"},
		"edited": {during: func(t *testing.T, h *lspHarness, uri, path string) {
			h.open(path, authLSPProvider)
			h.change(uri, edited)
		}, want: "manage-team"},
		"closed": {during: func(t *testing.T, h *lspHarness, uri, path string) {
			h.open(path, authLSPProvider)
			h.change(uri, edited)
			h.closeDocument(uri)
		}, want: "view-dashboard"},
		"deleted": {during: func(t *testing.T, h *lspHarness, uri, path string) {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			h.notify("workspace/didChangeWatchedFiles", map[string]interface{}{
				"changes": []map[string]interface{}{{"uri": uri, "type": 3}},
			})
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				h, _, path := unindexedAuthWorkspace(t, "")
				defer h.close()
				uri := symbols.PathToURI(path)
				ws := h.server.mainFolder().workspace
				reading, resume := make(chan struct{}), make(chan struct{})
				// Held at the provider, or if that was open before, when more than
				// the scan reads it, at the policy, which the scan reads first.
				holdAt := uri
				if c.before != nil {
					holdAt = symbols.PathToURI(filepath.Join(ws.RootPath, "app", "Policies", "PostPolicy.php"))
				}
				var hold atomic.Bool
				ws.Authorization = frameworklaravel.NewAuthorization(ws.RootPath, ws.Index, func(of string) phpparser.GrammarRange {
					if of == holdAt && hold.CompareAndSwap(true, false) {
						close(reading)
						<-resume
					}
					return ws.Index.GrammarOf(of)
				})
				if c.before != nil {
					c.before(t, h, uri, path)
					synctest.Wait()
				}
				hold.Store(true)
				h.notify("initialized", map[string]interface{}{})
				<-reading
				if c.during != nil {
					c.during(t, h, uri, path)
				}
				time.Sleep(time.Second)
				synctest.Wait()
				close(resume)
				synctest.Wait()
				names := ws.Authorization.AbilityNames()
				names = slices.DeleteFunc(slices.Clone(names), func(name string) bool { return name == "publish" }) // the policy's
				if got := strings.Join(names, " "); got != c.want {
					t.Errorf("abilities after the scan = %q, want %q", got, c.want)
				}
			})
		})
	}
}

// The abilities are read even when the scan of the routes panics.
func TestAPanicInTheRouteScanLeavesTheAbilities(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		h, _, _ := unindexedAuthWorkspace(t, "")
		defer h.close()
		ws := h.server.mainFolder().workspace
		writeProjectFiles(t, ws.RootPath, map[string]string{"routes/web.php": "<?php\n"})
		var panicked atomic.Bool
		ws.RouteIndex = frameworklaravel.NewRouteIndex(ws.RootPath, func(of string) phpparser.GrammarRange {
			if panicked.CompareAndSwap(false, true) {
				panic("boom")
			}
			return ws.Index.GrammarOf(of)
		})
		h.notify("initialized", map[string]interface{}{})
		synctest.Wait()
		if !panicked.Load() {
			t.Error("the routes were not scanned")
		}
		if names := ws.Authorization.AbilityNames(); !slices.Contains(names, "view-dashboard") {
			t.Errorf("abilities = %v", names)
		}
	})
}
