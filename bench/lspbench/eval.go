package main

// eval.go — asks one server one question and grades the answer.
//
// Grading is deliberately shape-tolerant: servers phrase hover text
// differently, return Location vs LocationLink, hierarchical vs flat symbols.
// A case fails only when the *information* is missing or wrong, never because
// of formatting.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Tusk-PHP/lsp/internal/document"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// Status values for a graded case.
const (
	StatusPass        = "pass"
	StatusFail        = "fail"
	StatusUnsupported = "unsupported"
	StatusSkipped     = "skipped"
	StatusError       = "error"
)

// CaseResult is one server's graded answer to one case.
type CaseResult struct {
	ID        string   `json:"id"`
	Feature   string   `json:"feature"`
	Workspace string   `json:"workspace"`
	Tags      []string `json:"tags,omitempty"`
	Status    string   `json:"status"`
	Detail    string   `json:"detail,omitempty"`
	// After names what the case did first ("typing", "a disk change"): its
	// latency is reported apart from the plain cases of its feature.
	After     string                 `json:"after,omitempty"`
	LatencyMs []float64              `json:"latencyMs,omitempty"`
	Meta      map[string]interface{} `json:"meta,omitempty"`
}

// session is one live server bound to one workspace.
type session struct {
	client   *Client
	root     string
	caps     map[string]interface{}
	open     map[string]bool
	versions map[string]int // the last didOpen or didChange version per open URI
	srcCache map[string]string
	timeout  time.Duration
	diagWait time.Duration
	sawDiags bool
}

func (s *session) source(rel string) (string, error) {
	if src, ok := s.srcCache[rel]; ok {
		return src, nil
	}
	b, err := os.ReadFile(filepath.Join(s.root, rel))
	if err != nil {
		return "", err
	}
	s.srcCache[rel] = string(b)
	return string(b), nil
}

func (s *session) uri(rel string) string { return pathToURI(filepath.Join(s.root, rel)) }

func (s *session) didOpen(rel string) error {
	uri := s.uri(rel)
	if s.open[uri] {
		return nil
	}
	src, err := s.source(rel)
	if err != nil {
		return err
	}
	if err := s.client.Notify("textDocument/didOpen", map[string]interface{}{
		"textDocument": map[string]interface{}{
			"uri": uri, "languageId": "php", "version": 1, "text": src,
		},
	}); err != nil {
		return err
	}
	s.open[uri] = true
	s.versions[uri] = 1
	return nil
}

func (s *session) didClose(rel string) {
	uri := s.uri(rel)
	if !s.open[uri] {
		return
	}
	_ = s.client.Notify("textDocument/didClose", map[string]interface{}{
		"textDocument": map[string]interface{}{"uri": uri},
	})
	delete(s.open, uri)
}

// supports reports whether the server advertised the capability a feature needs.
func (s *session) supports(feature string) bool {
	key := map[string]string{
		"hover":           "hoverProvider",
		"definition":      "definitionProvider",
		"typeDefinition":  "typeDefinitionProvider",
		"implementation":  "implementationProvider",
		"references":      "referencesProvider",
		"completion":      "completionProvider",
		"documentSymbol":  "documentSymbolProvider",
		"workspaceSymbol": "workspaceSymbolProvider",
		"signatureHelp":   "signatureHelpProvider",
		"rename":          "renameProvider",
	}[feature]
	if key == "" {
		return true // diagnostics are pushed; there is no capability to check
	}
	v, ok := s.caps[key]
	if !ok || v == nil {
		return false
	}
	if b, isBool := v.(bool); isBool {
		return b
	}
	return true // options object counts as supported
}

// Run executes a case: warmup calls, then repeat timed calls, then grading.
func (s *session) Run(c Case, workspace string, warmup, repeat int) CaseResult {
	res := CaseResult{ID: c.ID, Feature: c.Feature, Workspace: workspace, Tags: c.Tags, After: c.Before.kind(), Meta: map[string]interface{}{}}
	if !s.supports(c.Feature) {
		res.Status = StatusUnsupported
		res.Detail = "capability not advertised"
		return res
	}
	if c.Feature == "diagnostics" {
		return s.runDiagnostics(c, res, repeat)
	}
	undo, err := s.prepare(c)
	defer undo()
	if err != nil {
		res.Status, res.Detail = StatusError, err.Error()
		return res
	}
	if err := s.didOpen(c.File); err != nil {
		res.Status, res.Detail = StatusError, err.Error()
		return res
	}
	src, err := s.source(c.File)
	if err != nil {
		res.Status, res.Detail = StatusError, err.Error()
		return res
	}
	var pos Position
	if featureNeedsPosition(c.Feature) {
		pos, err = resolveCaret(src, c)
		if err != nil {
			res.Status, res.Detail = StatusError, err.Error()
			return res
		}
		res.Meta["position"] = fmt.Sprintf("%d:%d", pos.Line+1, pos.Character+1)
	}
	method, params := s.request(c, pos)

	if c.Before != nil && c.Before.WriteFile != nil {
		if !s.awaitPass(c, method, params, src, pos, &res) {
			return res
		}
	}
	for i := 0; i < warmup; i++ {
		if err := s.beforeCall(c, &res); err != nil {
			res.Status, res.Detail = StatusError, err.Error()
			return res
		}
		ctx, cancel := context.WithTimeout(context.Background(), s.timeout)
		_, _ = s.client.Call(ctx, method, params)
		cancel()
	}
	var last json.RawMessage
	for i := 0; i < repeat; i++ {
		if err := s.beforeCall(c, &res); err != nil {
			res.Status, res.Detail = StatusError, err.Error()
			return res
		}
		ctx, cancel := context.WithTimeout(context.Background(), s.timeout)
		start := time.Now()
		raw, callErr := s.client.Call(ctx, method, params)
		elapsed := time.Since(start)
		cancel()
		if callErr != nil {
			res.Status, res.Detail = StatusError, callErr.Error()
			return res
		}
		res.LatencyMs = append(res.LatencyMs, float64(elapsed.Microseconds())/1000)
		last = raw
	}
	s.grade(c, last, &res, src, pos)
	return res
}

func (s *session) request(c Case, pos Position) (string, map[string]interface{}) {
	uri := s.uri(c.File)
	doc := map[string]interface{}{"uri": uri}
	base := map[string]interface{}{"textDocument": doc, "position": pos}
	switch c.Feature {
	case "hover":
		return "textDocument/hover", base
	case "definition":
		return "textDocument/definition", base
	case "typeDefinition":
		return "textDocument/typeDefinition", base
	case "implementation":
		return "textDocument/implementation", base
	case "references":
		base["context"] = map[string]interface{}{"includeDeclaration": true}
		return "textDocument/references", base
	case "completion":
		base["context"] = map[string]interface{}{"triggerKind": 1}
		return "textDocument/completion", base
	case "signatureHelp":
		base["context"] = map[string]interface{}{"triggerKind": 1, "isRetrigger": false}
		return "textDocument/signatureHelp", base
	case "rename":
		base["newName"] = c.NewName
		return "textDocument/rename", base
	case "documentSymbol":
		return "textDocument/documentSymbol", map[string]interface{}{"textDocument": doc}
	case "workspaceSymbol":
		return "workspace/symbol", map[string]interface{}{"query": c.Query}
	}
	return "", nil
}

func (s *session) grade(c Case, raw json.RawMessage, res *CaseResult, src string, pos Position) {
	switch c.Feature {
	case "hover", "signatureHelp":
		text := normalizeSpace(flattenText(raw))
		res.Meta["text"] = truncate(text, 400)
		if text == "" {
			res.Status, res.Detail = StatusFail, "empty response"
			return
		}
		var missing, forbidden []string
		for _, want := range c.Expect.Contains {
			if !strings.Contains(text, want) {
				missing = append(missing, want)
			}
		}
		if any := c.Expect.ContainsAny; len(any) > 0 && !slices.ContainsFunc(any, func(want string) bool { return strings.Contains(text, want) }) {
			missing = append(missing, strings.Join(any, " or "))
		}
		for _, no := range c.Expect.NotContains {
			if strings.Contains(text, no) {
				forbidden = append(forbidden, no)
			}
		}
		if len(missing) == 0 && len(forbidden) == 0 {
			res.Status = StatusPass
			return
		}
		res.Status = StatusFail
		res.Detail = strings.TrimSpace(fmt.Sprintf("missing %v unexpected %v", missing, forbidden))

	case "definition", "typeDefinition", "implementation":
		locs := parseLocations(raw)
		res.Meta["targets"] = summarizeLocations(locs, s.root, 3)
		if len(locs) == 0 {
			res.Status, res.Detail = StatusFail, "no target returned"
			return
		}
		for _, l := range locs {
			p, err := symbols.URIToPath(l.URI)
			if err != nil {
				continue
			}
			if c.Expect.TargetFile != "" && !strings.HasSuffix(filepath.ToSlash(p), c.Expect.TargetFile) {
				continue
			}
			if c.Expect.TargetSymbol != "" && !lineContains(p, l.Range.Start.Line, c.Expect.TargetSymbol) {
				continue
			}
			res.Status = StatusPass
			return
		}
		res.Status = StatusFail
		res.Detail = fmt.Sprintf("no target matched %s / %q", c.Expect.TargetFile, c.Expect.TargetSymbol)

	case "completion":
		labels := parseCompletionLabels(raw, lineAt(src, pos.Line), pos)
		res.Meta["itemCount"] = len(labels)
		index := map[string]int{}
		for i, l := range labels {
			if _, seen := index[l]; !seen {
				index[l] = i
			}
		}
		var missing []string
		ranks := map[string]int{}
		for _, want := range c.Expect.Items {
			if i, ok := index[want]; ok {
				ranks[want] = i + 1
			} else {
				missing = append(missing, want)
			}
		}
		var forbidden []string
		for _, no := range c.Expect.Forbid {
			if _, ok := index[no]; ok {
				forbidden = append(forbidden, no)
			}
		}
		if len(ranks) > 0 {
			res.Meta["ranks"] = ranks
		}
		if len(missing) == 0 && len(forbidden) == 0 {
			res.Status = StatusPass
			return
		}
		res.Status = StatusFail
		res.Detail = strings.TrimSpace(fmt.Sprintf("missing %v unexpected %v (of %d items)", missing, forbidden, len(labels)))
		res.Meta["sampleItems"] = sample(labels, 20)

	case "documentSymbol", "workspaceSymbol":
		names := parseSymbolNames(raw)
		res.Meta["symbolCount"] = len(names)
		var missing []string
		for _, want := range c.Expect.Items {
			found := false
			for _, n := range names {
				if strings.Contains(n, want) {
					found = true
					break
				}
			}
			if !found {
				missing = append(missing, want)
			}
		}
		if len(missing) == 0 {
			res.Status = StatusPass
			return
		}
		res.Status, res.Detail = StatusFail, fmt.Sprintf("missing %v (of %d symbols)", missing, len(names))
		res.Meta["sampleSymbols"] = sample(names, 20)

	case "references":
		locs := parseLocations(raw)
		res.Meta["refCount"] = len(locs)
		res.Meta["refFiles"] = summarizeLocations(locs, s.root, 5)
		if c.Expect.MinCount > 0 && len(locs) < c.Expect.MinCount {
			res.Status, res.Detail = StatusFail, fmt.Sprintf("%d references, want >= %d", len(locs), c.Expect.MinCount)
			return
		}
		if c.Expect.MaxCount > 0 && len(locs) > c.Expect.MaxCount {
			res.Status, res.Detail = StatusFail, fmt.Sprintf("%d references, want <= %d", len(locs), c.Expect.MaxCount)
			return
		}
		var missing []string
		for _, want := range c.Expect.Files {
			found := false
			for _, l := range locs {
				if p, err := symbols.URIToPath(l.URI); err == nil && strings.HasSuffix(filepath.ToSlash(p), want) {
					found = true
					break
				}
			}
			if !found {
				missing = append(missing, want)
			}
		}
		if len(missing) == 0 {
			res.Status = StatusPass
			return
		}
		res.Status, res.Detail = StatusFail, fmt.Sprintf("no reference in %v", missing)

	case "rename":
		s.gradeRename(c, raw, res)

	default:
		res.Status, res.Detail = StatusError, "unknown feature "+c.Feature
	}
}

// featureNeedsPosition reports whether a feature is asked at a caret.
func featureNeedsPosition(feature string) bool {
	switch feature {
	case "workspaceSymbol", "documentSymbol":
		return false
	}
	return true
}

// parseLocations accepts Location, Location[], LocationLink[] or null.
func parseLocations(raw json.RawMessage) []location {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var single location
	if err := json.Unmarshal(raw, &single); err == nil && single.URI != "" {
		return []location{single}
	}
	var list []struct {
		URI          string    `json:"uri"`
		Range        lspRange  `json:"range"`
		TargetURI    string    `json:"targetUri"`
		TargetRange  lspRange  `json:"targetRange"`
		TargetSelect *lspRange `json:"targetSelectionRange"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil
	}
	out := make([]location, 0, len(list))
	for _, l := range list {
		if l.TargetURI != "" {
			r := l.TargetRange
			if l.TargetSelect != nil {
				r = *l.TargetSelect
			}
			out = append(out, location{URI: l.TargetURI, Range: r})
			continue
		}
		if l.URI != "" {
			out = append(out, location{URI: l.URI, Range: l.Range})
		}
	}
	return out
}

func summarizeLocations(locs []location, root string, max int) []string {
	seen := map[string]bool{}
	var out []string
	for _, l := range locs {
		p, err := symbols.URIToPath(l.URI)
		if err != nil {
			p = l.URI
		} else if rel, err := filepath.Rel(root, p); err == nil && !strings.HasPrefix(rel, "..") {
			p = rel
		}
		key := fmt.Sprintf("%s:%d", filepath.ToSlash(p), l.Range.Start.Line+1)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, key)
		if len(out) >= max {
			break
		}
	}
	return out
}

// parseCompletionLabels accepts CompletionList or CompletionItem[] and returns
// the name each item completes to, which is what the editor matches against
// what the user types. That is the item's filterText when it has one, else its
// label without a trailing parameter list, so "setName($name)" and "setName"
// grade the same. When the item's edit range starts before the caret, the text
// already typed inside that range is dropped, so a server that replaces
// "app." with "app.name" and one that inserts "name" after it both offer "name".
func parseCompletionLabels(raw json.RawMessage, line string, caret Position) []string {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	type textEdit struct {
		Range  *lspRange `json:"range"`
		Insert *lspRange `json:"insert"`
	}
	type item struct {
		Label      string    `json:"label"`
		FilterText string    `json:"filterText"`
		InsertText string    `json:"insertText"`
		TextEdit   *textEdit `json:"textEdit"`
	}
	extract := func(items []item) []string {
		out := make([]string, 0, len(items))
		for _, it := range items {
			name := strings.TrimSpace(it.FilterText)
			if name == "" {
				name = strings.TrimSpace(it.Label)
				if i := strings.IndexByte(name, '('); i > 0 && strings.HasSuffix(name, ")") {
					name = name[:i]
				}
			}
			if it.TextEdit != nil {
				r := it.TextEdit.Range
				if r == nil {
					r = it.TextEdit.Insert
				}
				if r != nil && r.Start.Line == caret.Line && r.Start.Character < caret.Character {
					typed := utf16Slice(line, r.Start.Character, caret.Character)
					if typed != "" && typed != name && strings.HasPrefix(name, typed) {
						name = name[len(typed):]
					}
				}
			}
			out = append(out, name)
		}
		return out
	}
	var list struct {
		Items []item `json:"items"`
	}
	if err := json.Unmarshal(raw, &list); err == nil && list.Items != nil {
		return extract(list.Items)
	}
	var arr []item
	if err := json.Unmarshal(raw, &arr); err == nil {
		return extract(arr)
	}
	return nil
}

// parseSymbolNames accepts DocumentSymbol[] (nested) or SymbolInformation[].
func parseSymbolNames(raw json.RawMessage) []string {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var nodes []struct {
		Name          string            `json:"name"`
		ContainerName string            `json:"containerName"`
		Children      []json.RawMessage `json:"children"`
	}
	if err := json.Unmarshal(raw, &nodes); err != nil {
		return nil
	}
	var out []string
	for _, n := range nodes {
		if n.ContainerName != "" {
			out = append(out, n.ContainerName+"\\"+n.Name, n.Name)
		} else {
			out = append(out, n.Name)
		}
		for _, child := range n.Children {
			out = append(out, parseSymbolNames(mustArray(child))...)
		}
	}
	return out
}

func mustArray(raw json.RawMessage) json.RawMessage {
	return json.RawMessage("[" + string(raw) + "]")
}

// flattenText pulls every human-readable string out of a hover or signature
// help payload, whatever nesting the server chose.
func flattenText(raw json.RawMessage) string {
	var v interface{}
	if json.Unmarshal(raw, &v) != nil {
		return ""
	}
	var sb strings.Builder
	var walk func(interface{})
	walk = func(node interface{}) {
		switch t := node.(type) {
		case string:
			sb.WriteString(t)
			sb.WriteString("\n")
		case []interface{}:
			for _, item := range t {
				walk(item)
			}
		case map[string]interface{}:
			// Prefer the documented text carriers; ignore metadata keys.
			for _, key := range []string{"contents", "value", "label", "documentation", "signatures", "parameters"} {
				if child, ok := t[key]; ok {
					walk(child)
				}
			}
		}
	}
	walk(v)
	return sb.String()
}

// sample returns at most n entries, for putting a readable slice of a large
// response into the report.
func sample(items []string, n int) []string {
	if len(items) <= n {
		return items
	}
	return append(append([]string{}, items[:n]...), fmt.Sprintf("… +%d more", len(items)-n))
}

func normalizeSpace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func lineContains(path string, line int, want string) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	lines := strings.Split(string(b), "\n")
	// Allow a small window: servers disagree on whether a definition points at
	// the docblock, the attribute, or the declaration itself.
	for i := line - 2; i <= line+2; i++ {
		if i >= 0 && i < len(lines) && strings.Contains(lines[i], want) {
			return true
		}
	}
	return false
}

func percentile(values []float64, p float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	if len(sorted) == 1 {
		return sorted[0]
	}
	idx := int(p * float64(len(sorted)-1))
	return sorted[idx]
}

// lineAt returns line n (0-based) of src, without its line break.
func lineAt(src string, n int) string {
	for i := 0; i < n; i++ {
		nl := strings.IndexByte(src, '\n')
		if nl < 0 {
			return ""
		}
		src = src[nl+1:]
	}
	if nl := strings.IndexByte(src, '\n'); nl >= 0 {
		src = src[:nl]
	}
	return strings.TrimSuffix(src, "\r")
}

func utf16Slice(line string, from, to int) string {
	cols := document.NewColumns(line, document.UTF16)
	start, end := cols.FromClient(0, from), min(cols.FromClient(0, to), len(line))
	if start > len(line) || end < start {
		return ""
	}
	return line[start:end]
}
