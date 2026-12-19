package main

// diagnostics.go — grades pushed diagnostics, which have no request to time.

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// runDiagnostics grades pushed diagnostics: close, reopen, wait for a publish.
func (s *session) runDiagnostics(c Case, res CaseResult, repeat int) CaseResult {
	src, err := s.source(c.File)
	if err != nil {
		res.Status, res.Detail = StatusError, err.Error()
		return res
	}
	var pos Position
	if c.Anchor != "" {
		if pos, err = resolveCaret(src, c); err != nil {
			res.Status, res.Detail = StatusError, err.Error()
			return res
		}
		res.Meta["position"] = fmt.Sprintf("%d:%d", pos.Line+1, pos.Character+1)
	}
	uri := s.uri(c.File)
	var last json.RawMessage
	var published bool
	for i := 0; i < repeat; i++ {
		s.didClose(c.File)
		s.client.ClearDiagnostics(uri)
		start := time.Now()
		if err := s.didOpen(c.File); err != nil {
			res.Status, res.Detail = StatusError, err.Error()
			return res
		}
		// Some servers only analyse on save. An editor sends this too, so
		// sending it keeps the comparison about analysis, not about which
		// notification a server happens to listen for.
		_ = s.client.Notify("textDocument/didSave", map[string]interface{}{
			"textDocument": map[string]interface{}{"uri": uri},
			"text":         src,
		})
		first, params, ok := s.waitForDiagnostics(uri, start)
		if !ok {
			continue
		}
		published = true
		s.sawDiags = true
		// Latency is time to the first publish — what the user sees. Grading
		// uses the settled payload, so a server that refines its answer is not
		// penalised for publishing early.
		res.LatencyMs = append(res.LatencyMs, float64(first.Microseconds())/1000)
		last = params
	}
	if !published {
		if c.Expect.Clean {
			res.Status, res.Detail = StatusPass, "no diagnostics published"
			return res
		}
		res.Status, res.Detail = StatusFail, "no diagnostics published within timeout"
		return res
	}
	items := parseDiagnostics(last)
	res.Meta["diagnosticCount"] = len(items)
	if c.Expect.Clean {
		// Only errors and warnings count as false positives. Hints and
		// information (unused import, style nudges) are opinions, not claims
		// that the code is wrong.
		var loud []diagnostic
		for _, d := range items {
			if d.Severity == 0 || d.Severity <= 2 {
				loud = append(loud, d)
			}
		}
		res.Meta["errorOrWarningCount"] = len(loud)
		if len(loud) == 0 {
			res.Status = StatusPass
			return res
		}
		res.Status = StatusFail
		res.Detail = fmt.Sprintf("expected none, got %d: %s", len(loud), truncate(loud[0].Message, 120))
		return res
	}
	for _, d := range items {
		if d.Range.Start.Line != pos.Line {
			continue
		}
		if c.Expect.Code != "" && !strings.Contains(strings.ToLower(d.Code), strings.ToLower(c.Expect.Code)) {
			continue
		}
		if !messageMatches(d.Message, c.Expect.MessageAny) {
			continue
		}
		res.Status = StatusPass
		res.Meta["matched"] = truncate(d.Message, 160)
		return res
	}
	res.Status = StatusFail
	res.Detail = fmt.Sprintf("no diagnostic on line %d matching code=%q message=%v (%d published)", pos.Line+1, c.Expect.Code, c.Expect.MessageAny, len(items))
	if len(items) > 0 {
		res.Meta["published"] = truncate(items[0].Message, 160)
	}
	return res
}

// messageMatches reports whether a diagnostic message uses any of the accepted
// wordings. An empty list accepts anything on the right line.
func messageMatches(message string, any []string) bool {
	if len(any) == 0 {
		return true
	}
	lower := strings.ToLower(message)
	for _, want := range any {
		if strings.Contains(lower, strings.ToLower(want)) {
			return true
		}
	}
	return false
}

// waitForDiagnostics returns the delay until the first publish for a URI and
// the payload once publishing has settled. Servers commonly publish twice —
// syntax first, semantics after — and some publish an empty list before their
// index is warm, so the settled payload is the fair one to grade.
func (s *session) waitForDiagnostics(uri string, after time.Time) (time.Duration, json.RawMessage, bool) {
	const settle = 1500 * time.Millisecond
	deadline := time.Now().Add(s.diagWait)
	var (
		first    time.Duration
		latest   json.RawMessage
		latestAt time.Time
		got      bool
	)
	for time.Now().Before(deadline) {
		params, at, ok := s.client.Diagnostics(uri)
		if ok && at.After(after) && at.After(latestAt) {
			if !got {
				first = at.Sub(after)
				got = true
			}
			latest, latestAt = params, at
		}
		if got && time.Since(latestAt) > settle {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	return first, latest, got
}

// ---------------------------------------------------------------------------
// Response shape normalizers
// ---------------------------------------------------------------------------

type lspRange struct {
	Start Position `json:"start"`
	End   Position `json:"end"`
}

type location struct {
	URI   string   `json:"uri"`
	Range lspRange `json:"range"`
}

type diagnostic struct {
	Range    lspRange `json:"range"`
	Message  string   `json:"message"`
	Code     string   `json:"-"`
	RawCode  any      `json:"code"`
	Source   string   `json:"source"`
	Severity int      `json:"severity"`
}

func parseDiagnostics(raw json.RawMessage) []diagnostic {
	var p struct {
		Diagnostics []diagnostic `json:"diagnostics"`
	}
	if json.Unmarshal(raw, &p) != nil {
		return nil
	}
	for i := range p.Diagnostics {
		switch v := p.Diagnostics[i].RawCode.(type) {
		case string:
			p.Diagnostics[i].Code = v
		case float64:
			p.Diagnostics[i].Code = fmt.Sprintf("%.0f", v)
		}
	}
	return p.Diagnostics
}
