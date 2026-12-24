package mcpserver

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/indexing"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/session"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/textpos"
)

type DiagnosticsInput struct {
	Path string `json:"path,omitempty" jsonschema:"optional workspace-relative or absolute PHP file path"`
}

type FileDiagnostics struct {
	Path        string                `json:"path"`
	Diagnostics []protocol.Diagnostic `json:"diagnostics"`
}

type DiagnosticsOutput struct {
	Files []FileDiagnostics `json:"files"`
}

func (s *Service) projectDiagnostics(path string) (DiagnosticsOutput, error) {
	rt := s.runtime()
	if rt.Session == nil {
		return DiagnosticsOutput{}, nil
	}

	targets, err := s.diagnosticTargets(path)
	if err != nil {
		return DiagnosticsOutput{}, err
	}
	out := DiagnosticsOutput{Files: make([]FileDiagnostics, 0, len(targets))}
	for _, relPath := range targets {
		absPath := relPath
		if !filepath.IsAbs(absPath) {
			absPath = filepath.Join(s.RootPath, relPath)
		}
		if !indexing.SourcesFor(s.Framework).Has(absPath) {
			continue
		}
		data, err := textpos.ReadText(absPath)
		if err != nil {
			continue
		}
		uri := symbols.PathToURI(absPath)
		diags := rt.Session.AnalyzeAll(uri, data)
		out.Files = append(out.Files, FileDiagnostics{
			Path:        normalizedRelativePath(s.RootPath, absPath),
			Diagnostics: session.LSPDiagnostics(diags),
		})
	}
	sort.Slice(out.Files, func(i, j int) bool { return out.Files[i].Path < out.Files[j].Path })
	return out, nil
}

func (s *Service) diagnosticTargets(path string) ([]string, error) {
	if strings.TrimSpace(path) != "" {
		absPath := s.resolveDiagnosticPath(path)
		if !s.isPathReadable(absPath) {
			return nil, fmt.Errorf("path %q is outside MCP allowed roots or inside denied paths", path)
		}
		return []string{absPath}, nil
	}

	uris := s.runtime().Workspace.Index.GetAllFileURIs()
	seen := map[string]bool{}
	var files []string
	for _, uri := range uris {
		absPath, err := symbols.URIToPath(uri)
		if err != nil || !strings.HasPrefix(absPath, s.RootPath) || !s.isPathReadable(absPath) {
			continue
		}
		rel := normalizedRelativePath(s.RootPath, absPath)
		if rel == "" || s.runtime().Workspace.Index.InVendorDir(uri) {
			continue
		}
		if seen[rel] {
			continue
		}
		seen[rel] = true
		files = append(files, rel)
	}
	sort.Strings(files)
	return files, nil
}

func (s *Service) resolveDiagnosticPath(path string) string {
	path = filepath.Clean(path)
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(s.RootPath, path)
}
