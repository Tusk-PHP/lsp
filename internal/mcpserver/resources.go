package mcpserver

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Tusk-PHP/lsp/internal/config"
)

type ProjectSummary struct {
	RootPath         string   `json:"rootPath"`
	Framework        string   `json:"framework"`
	PHPVersion       string   `json:"phpVersion"`
	PHPVersionSource string   `json:"phpVersionSource"`
	IndexedFiles     int      `json:"indexedFiles"`
	RouteCount       int      `json:"routeCount"`
	SchemaSource     string   `json:"schemaSource,omitempty"`
	SchemaTables     []string `json:"schemaTables,omitempty"`
	ContractVersion  int      `json:"contractVersion"`
}

func (s *Service) registerResources() {
	s.Server.AddResource(&mcp.Resource{
		Name:        "project-summary",
		Title:       "Project Summary",
		Description: "Condensed project metadata for AI agents.",
		MIMEType:    "application/json",
		URI:         s.projectSummaryURI,
	}, func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return jsonResource(s.projectSummaryURI, s.projectSummary())
	})

	s.Server.AddResource(&mcp.Resource{
		Name:        "db-schema-compact",
		Title:       "Compact DB Schema",
		Description: "Compact projection of the live database schema, keyed by table.",
		MIMEType:    "application/json",
		URI:         s.dbSchemaURI,
	}, func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return jsonResource(s.dbSchemaURI, compactSchemaDocument(s.runtime().Workspace.Schema))
	})

	s.Server.AddResource(&mcp.Resource{
		Name:        "php-symbols",
		Title:       "PHP Symbols",
		Description: "Compact top-level symbol catalog for the indexed workspace.",
		MIMEType:    "application/json",
		URI:         s.phpSymbolsURI,
	}, func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return jsonResource(s.phpSymbolsURI, s.symbolCatalog())
	})

	if s.Framework == "laravel" {
		s.Server.AddResource(&mcp.Resource{
			Name:        "laravel-routes",
			Title:       "Laravel Routes",
			Description: "Laravel route names and definition locations.",
			MIMEType:    "application/json",
			URI:         s.laravelRoutesURI,
		}, func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return jsonResource(s.laravelRoutesURI, s.laravelRoutes())
		})

		s.Server.AddResource(&mcp.Resource{
			Name:        "laravel-models",
			Title:       "Laravel Models",
			Description: "Indexed Laravel Eloquent models and resolved table names.",
			MIMEType:    "application/json",
			URI:         s.laravelModelsURI,
		}, func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return jsonResource(s.laravelModelsURI, s.laravelModels())
		})
	}

	if config.FeatureFramework(s.Framework) == "symfony" {
		s.Server.AddResource(&mcp.Resource{
			Name:        "symfony-routes",
			Title:       "Symfony Routes",
			Description: "Symfony route names, paths, and declaration locations.",
			MIMEType:    "application/json",
			URI:         s.symfonyRoutesURI,
		}, func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return jsonResource(s.symfonyRoutesURI, s.symfonyRoutes())
		})
	}
}

func (s *Service) projectSummary() ProjectSummary {
	ws := s.runtime().Workspace
	var rc int
	if ws.RouteIndex != nil {
		rc = len(ws.RouteIndex.Names())
	} else if config.FeatureFramework(ws.Framework) == "symfony" {
		rc = len(ws.SymfonyRoutes)
	}
	return ProjectSummary{
		RootPath:         s.RootPath,
		Framework:        s.Framework,
		PHPVersion:       ws.Profile().PHPVersion,
		PHPVersionSource: *s.profileSource.Load(),
		IndexedFiles:     len(ws.Index.GetAllFileURIs()),
		RouteCount:       rc,
		SchemaSource:     schemaSource(ws.Schema),
		SchemaTables:     sortedStrings(compactSchemaTableNames(ws.Schema)),
		ContractVersion:  ContractVersion,
	}
}

func (s *Service) projectSummaryMarkdown() string {
	summary := s.projectSummary()
	var b strings.Builder
	b.WriteString("# Project Summary\n\n")
	b.WriteString("- Root: `" + summary.RootPath + "`\n")
	b.WriteString("- Framework: `" + summary.Framework + "`\n")
	b.WriteString("- PHP: `" + summary.PHPVersion + "` (" + summary.PHPVersionSource + ")\n")
	b.WriteString("- Indexed files: `" + strconv.Itoa(summary.IndexedFiles) + "`\n")
	b.WriteString("- Route count: `" + strconv.Itoa(summary.RouteCount) + "`\n")
	if len(summary.SchemaTables) > 0 {
		b.WriteString("- Schema tables: `" + strings.Join(summary.SchemaTables, "`, `") + "`\n")
	}
	if summary.SchemaSource != "" {
		b.WriteString("- Schema source: `" + summary.SchemaSource + "`\n")
	}
	return b.String()
}

func jsonResource(uri string, value any) (*mcp.ReadResourceResult, error) {
	body, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return nil, err
	}
	return &mcp.ReadResourceResult{
		Contents: []*mcp.ResourceContents{{
			URI:      uri,
			MIMEType: "application/json",
			Text:     string(body),
		}},
	}, nil
}
