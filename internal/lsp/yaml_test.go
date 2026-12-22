package lsp

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const servicesYAML = `parameters:
    app.admin_email: 'admin@example.com'

services:
    App\Mailer\Notifier:
        arguments:
            $from: '%app.admin_email%'
            $dir: '%kernel.pro'
            $dsn: '%env(MAILER_DSN)%'
            $port: '%env(int:MAI'
            $plain: %app.admin_email%
            $literal: '100%% off'
            # '%app.admin_email%' in a comment
`

// openYAML starts a server on a project with the given composer.json, opens
// its config/services.yaml and waits until the container has read it.
func openYAML(t *testing.T, composer string, waitForParameters bool) (*lspHarness, string, string) {
	t.Helper()
	h, root := startWatchedProject(t, map[string]string{
		"composer.json":        composer,
		"config/services.yaml": servicesYAML,
		".env":                 "APP_ENV=dev\nMAILER_DSN=smtp://localhost\n",
	}, map[string]interface{}{}, nil)
	<-h.server.mainFolder().indexed
	deadline := time.Now().Add(10 * time.Second)
	for waitForParameters && h.server.mainFolder().workspace.Container.Parameter("app.admin_email") == nil {
		if time.Now().After(deadline) {
			t.Fatal("the container never read the parameters")
		}
		time.Sleep(20 * time.Millisecond)
	}
	uri := symbols.PathToURI(filepath.Join(root, "config", "services.yaml"))
	h.notify("textDocument/didOpen", map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": uri, "languageId": "yaml", "version": 1, "text": servicesYAML},
	})
	return h, uri, root
}

func yamlRequest(t *testing.T, h *lspHarness, method, uri string, pos map[string]interface{}) string {
	t.Helper()
	return responseText(h.readResponse(h.send(method, map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": uri}, "position": pos,
	})))
}

func TestSymfonyYAMLParametersThroughTheServer(t *testing.T) {
	t.Parallel()
	h, uri, root := openYAML(t, `{"require": {"symfony/framework-bundle": "^7.0"}}`, true)

	got := yamlRequest(t, h, "textDocument/completion", uri, positionOf(t, servicesYAML, "'%kernel.pro", len("'%kernel.pro")))
	if !strings.Contains(got, `"label":"kernel.project_dir"`) || !strings.Contains(got, `"newText":"kernel.project_dir%"`) {
		t.Errorf("completion in '%%kernel.pro: %s", got)
	}
	got = yamlRequest(t, h, "textDocument/completion", uri, positionOf(t, servicesYAML, "'%app.admin", len("'%app.")))
	if !strings.Contains(got, `"label":"app.admin_email"`) {
		t.Errorf("completion in '%%app.: %s", got)
	}
	got = yamlRequest(t, h, "textDocument/completion", uri, positionOf(t, servicesYAML, "int:MAI", len("int:MAI")))
	if !strings.Contains(got, `"label":"MAILER_DSN"`) || !strings.Contains(got, `"newText":"MAILER_DSN)%"`) {
		t.Errorf("completion in %%env(int:MAI: %s", got)
	}
	for _, outside := range []string{"$from", "% off", "in a comment"} {
		if got := yamlRequest(t, h, "textDocument/completion", uri, positionOf(t, servicesYAML, outside, 2)); got != "" && strings.Contains(got, `"label"`) {
			t.Errorf("completion at %q offers: %s", outside, got)
		}
	}

	servicesURI := symbols.PathToURI(filepath.Join(root, "config", "services.yaml"))
	for _, anchor := range []string{"'%app.admin_email%'", "$plain: %app.admin"} {
		got = yamlRequest(t, h, "textDocument/definition", uri, positionOf(t, servicesYAML, anchor, strings.Index(anchor, "app.")+2))
		if !strings.Contains(got, `"uri":"`+servicesURI+`"`) || !strings.Contains(got, `"line":1`) {
			t.Errorf("definition of %s: %s", anchor, got)
		}
	}
	got = yamlRequest(t, h, "textDocument/definition", uri, positionOf(t, servicesYAML, "MAILER_DSN)", 2))
	if envURI := symbols.PathToURI(filepath.Join(root, ".env")); !strings.Contains(got, `"uri":"`+envURI+`"`) {
		t.Errorf("definition of MAILER_DSN: %s", got)
	}

	// Every other request on YAML gets an empty result, never PHP analysis.
	at := positionOf(t, servicesYAML, "'%app.admin_email%'", 3)
	for _, method := range []string{"textDocument/hover", "textDocument/documentSymbol", "textDocument/foldingRange", "textDocument/references", "textDocument/documentHighlight", "textDocument/signatureHelp", "textDocument/semanticTokens/full", "textDocument/inlayHint", "textDocument/codeAction", "textDocument/documentLink"} {
		resp := h.readResponse(h.send(method, map[string]interface{}{
			"textDocument": map[string]interface{}{"uri": uri}, "position": at,
			"range":   map[string]interface{}{"start": at, "end": at},
			"context": map[string]interface{}{"diagnostics": []interface{}{}, "includeDeclaration": true},
		}))
		if resp["error"] != nil || resp["result"] != nil {
			t.Errorf("%s on YAML: %s", method, responseText(resp))
		}
	}
}

func TestYAMLRequestWithInvalidParams(t *testing.T) {
	t.Parallel()
	h, uri, _ := openYAML(t, `{"require": {"symfony/framework-bundle": "^7.0"}}`, false)
	for _, method := range []string{"textDocument/completion", "textDocument/definition"} {
		resp := h.readResponse(h.send(method, map[string]interface{}{
			"textDocument": map[string]interface{}{"uri": uri}, "position": "not a position",
		}))
		if errObj, _ := resp["error"].(map[string]interface{}); errObj == nil || errObj["code"] != float64(codeInvalidParams) {
			t.Errorf("%s with invalid params: %s", method, responseText(resp))
		}
	}
}

func TestYAMLOutsideSymfonyAnswersNothing(t *testing.T) {
	t.Parallel()
	h, uri, _ := openYAML(t, `{"require": {"laravel/framework": "^11.0"}}`, false)
	if got := yamlRequest(t, h, "textDocument/completion", uri, positionOf(t, servicesYAML, "'%app.admin", len("'%app."))); strings.Contains(got, `"label"`) {
		t.Errorf("completion outside Symfony: %s", got)
	}
	resp := h.readResponse(h.send("textDocument/definition", map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": uri}, "position": positionOf(t, servicesYAML, "'%app.admin", 3),
	}))
	if resp["result"] != nil {
		t.Errorf("definition outside Symfony: %s", responseText(resp))
	}
}

func TestYAMLIsNeverCheckedAsPHP(t *testing.T) {
	t.Parallel()
	h, uri, root := openYAML(t, `{"require": {"symfony/framework-bundle": "^7.0"}}`, false)
	// YAML that would be PHP with findings if it were read as PHP.
	h.notify("textDocument/didChange", map[string]interface{}{
		"textDocument":   map[string]interface{}{"uri": uri, "version": 2},
		"contentChanges": []interface{}{map[string]interface{}{"text": "<?php\nundefined_function($x);\n"}},
	})
	phpURI := symbols.PathToURI(filepath.Join(root, "src", "Probe.php"))
	h.notify("textDocument/didOpen", map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": phpURI, "languageId": "php", "version": 1, "text": "<?php\nfunction probe() {}\n"},
	})
	h.server.republishOpenDocuments(h.server.mainFolder())
	// A response is written after every notification sent before it.
	h.readResponse(h.send("textDocument/hover", map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": phpURI}, "position": map[string]interface{}{"line": 0, "character": 0},
	}))
	for {
		select {
		case note := <-h.notes:
			if note["method"] == "textDocument/publishDiagnostics" && strings.Contains(responseText(note), uri) {
				t.Fatalf("diagnostics published for YAML: %s", responseText(note))
			}
		default:
			return
		}
	}
}

// BenchmarkDocumentRequest measures what routing YAML documents adds to every
// request on a PHP document.
func BenchmarkDocumentRequest(b *testing.B) {
	s := &Server{}
	id := json.RawMessage("1")
	msg := &jsonRPCMessage{
		ID:     &id,
		Method: "textDocument/completion",
		Params: []byte(`{"textDocument":{"uri":"file:///app/src/Controller/HomeController.php"},"position":{"line":42,"character":17},"context":{"triggerKind":1}}`),
	}
	b.ReportAllocs()
	for b.Loop() {
		if s.documentRequest(msg) {
			b.Fatal("a PHP document was taken for YAML")
		}
	}
}
