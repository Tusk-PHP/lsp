package main

// rename.go — grades textDocument/rename by the files its edit touches.

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// gradeRename passes when the WorkspaceEdit touches every file in
// expect.files and none in expect.unedited, with between expect.minCount and
// expect.maxCount text edits in all. The edit is never applied.
func (s *session) gradeRename(c Case, raw json.RawMessage, res *CaseResult) {
	files, edits := renamedFiles(raw)
	rel := make([]string, 0, len(files))
	for _, uri := range files {
		if p, err := symbols.URIToPath(uri); err == nil {
			if r, err := filepath.Rel(s.root, p); err == nil {
				p = r
			}
			rel = append(rel, filepath.ToSlash(p))
		}
	}
	sort.Strings(rel)
	res.Meta["editedFiles"] = sample(rel, 10)
	res.Meta["editCount"] = edits
	if len(rel) == 0 {
		res.Status, res.Detail = StatusFail, "no edit"
		return
	}
	if c.Expect.MinCount > 0 && edits < c.Expect.MinCount {
		res.Status, res.Detail = StatusFail, fmt.Sprintf("%d edits, want >= %d", edits, c.Expect.MinCount)
		return
	}
	if c.Expect.MaxCount > 0 && edits > c.Expect.MaxCount {
		res.Status, res.Detail = StatusFail, fmt.Sprintf("%d edits, want <= %d", edits, c.Expect.MaxCount)
		return
	}
	var missing, touched []string
	for _, want := range c.Expect.Files {
		if !anyHasSuffix(rel, want) {
			missing = append(missing, want)
		}
	}
	for _, keep := range c.Expect.Unedited {
		if anyHasSuffix(rel, keep) {
			touched = append(touched, keep)
		}
	}
	if len(missing) == 0 && len(touched) == 0 {
		res.Status = StatusPass
		return
	}
	res.Status = StatusFail
	res.Detail = strings.TrimSpace(fmt.Sprintf("not edited %v edited by mistake %v", missing, touched))
}

// renamedFiles lists the URIs a WorkspaceEdit changes, from either changes or
// documentChanges, and counts its text edits.
func renamedFiles(raw json.RawMessage) ([]string, int) {
	var edit struct {
		Changes         map[string][]json.RawMessage `json:"changes"`
		DocumentChanges []struct {
			TextDocument struct {
				URI string `json:"uri"`
			} `json:"textDocument"`
			Edits []json.RawMessage `json:"edits"`
		} `json:"documentChanges"`
	}
	if json.Unmarshal(raw, &edit) != nil {
		return nil, 0
	}
	seen := map[string]bool{}
	var files []string
	count := 0
	add := func(uri string, n int) {
		count += n
		if uri != "" && n > 0 && !seen[uri] {
			seen[uri] = true
			files = append(files, uri)
		}
	}
	for uri, edits := range edit.Changes {
		add(uri, len(edits))
	}
	for _, dc := range edit.DocumentChanges {
		add(dc.TextDocument.URI, len(dc.Edits))
	}
	return files, count
}

func anyHasSuffix(paths []string, suffix string) bool {
	for _, p := range paths {
		if strings.HasSuffix(p, suffix) {
			return true
		}
	}
	return false
}
