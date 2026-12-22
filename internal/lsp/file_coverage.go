package lsp

import (
	"slices"
	"sort"
	"time"

	"github.com/Tusk-PHP/lsp/internal/coverage"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// handleCoverageReport answers tusk/coverageReport with the loaded report's files
// and their totals. It reads from disk, so it doesn't hold up other requests.
func (s *Server) handleCoverageReport(msg *jsonRPCMessage) {
	folders := slices.Clone(s.allFolders())
	// The deepest folder that has a report on a file tells its coverage.
	slices.SortStableFunc(folders, func(a, b *folder) int { return len(b.root) - len(a.root) })
	s.goSafe("tusk/coverageReport", func() {
		var merged *protocol.CoverageReport
		for _, f := range folders {
			f.coverage.Refresh()
			merged = mergeCoverage(merged, coverageReport(f.coverage))
		}
		s.sendResponse(msg.ID, merged)
	})
}

// mergeCoverage adds the files of b that a doesn't have to a. The report is
// named after the newest of the two.
func mergeCoverage(a, b *protocol.CoverageReport) *protocol.CoverageReport {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	if b.Generated > a.Generated {
		a.Path, a.Generated = b.Path, b.Generated
	}
	known := make(map[string]bool, len(a.Files))
	for _, file := range a.Files {
		known[file.URI] = true
	}
	for _, file := range b.Files {
		if !known[file.URI] {
			a.Files = append(a.Files, file)
		}
	}
	return a
}

func coverageReport(store *coverage.Store) *protocol.CoverageReport {
	reportPath, generated, ok := store.ReportInfo()
	if !ok {
		return nil
	}
	report := &protocol.CoverageReport{
		Path:      reportPath,
		Generated: generated.UTC().Format(time.RFC3339),
		Files:     []protocol.CoverageFileSummary{},
	}
	for _, f := range store.Files() {
		local := store.LocalPath(f)
		if local == "" {
			continue
		}
		file, stale := store.File(local)
		if file == nil {
			continue
		}
		summary := protocol.CoverageFileSummary{
			URI:             symbols.PathToURI(local),
			Stale:           stale,
			CoveredLines:    file.Covered(),
			ExecutableLines: len(file.Lines),
		}
		for _, m := range file.Methods {
			if m.Executable == 0 {
				continue
			}
			summary.Methods++
			if m.Covered > 0 {
				summary.CoveredMethods++
			}
		}
		report.Files = append(report.Files, summary)
	}
	return report
}

// handleFileCoverage answers tusk/fileCoverage with a file's lines and methods.
// Like hover, it never reads the report on this path, and answers null when
// coverage is unknown so a missing file never reads as untested.
func (s *Server) handleFileCoverage(msg *jsonRPCMessage) {
	params, ok := s.decodeParams[protocol.FileCoverageParams](msg)
	if !ok {
		return
	}
	path, err := symbols.URIToPath(params.TextDocument.URI)
	if err != nil {
		s.sendResponse(msg.ID, nil)
		return
	}
	for _, f := range s.foldersWith(params.TextDocument.URI) {
		f.coverage.RefreshAsync()
		if file, stale := f.coverage.File(path); file != nil {
			s.sendResponse(msg.ID, fileCoverageResult(params.TextDocument.URI, file, stale))
			return
		}
	}
	s.sendResponse(msg.ID, nil)
}

func fileCoverageResult(uri string, file *coverage.File, stale bool) *protocol.FileCoverage {
	result := &protocol.FileCoverage{
		URI:     uri,
		Stale:   stale,
		Lines:   make([]protocol.LineCoverage, 0, len(file.Lines)),
		Methods: make([]protocol.MethodCoverage, 0, len(file.Methods)),
	}
	for line, hits := range file.Lines {
		result.Lines = append(result.Lines, protocol.LineCoverage{Line: line - 1, Hits: hits})
	}
	sort.Slice(result.Lines, func(i, j int) bool { return result.Lines[i].Line < result.Lines[j].Line })
	for _, m := range file.Methods {
		// With no executable lines there's nothing a test could have reached, so
		// listing it would read as untested.
		if m.Executable == 0 {
			continue
		}
		hits := m.Hits
		if hits == 0 {
			hits = m.Covered
		}
		result.Methods = append(result.Methods, protocol.MethodCoverage{
			Name:       m.Name,
			Line:       m.Line - 1,
			EndLine:    m.EndLine - 1,
			Hits:       hits,
			Covered:    m.Covered,
			Executable: m.Executable,
		})
	}
	return result
}
