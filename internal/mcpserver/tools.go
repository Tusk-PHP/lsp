package mcpserver

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Tusk-PHP/lsp/internal/config"
)

func (s *Service) registerTools() {
	mcp.AddTool(s.Server, &mcp.Tool{
		Name:        "php_project_summary",
		Description: "Return a concise summary of the PHP project, framework, indexed files, and live schema availability.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, ProjectSummary, error) {
		return nil, s.projectSummary(), nil
	})

	mcp.AddTool(s.Server, &mcp.Tool{
		Name:        "php_find_symbol",
		Description: "Find PHP symbols by exact name, name prefix, or FQN prefix.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in FindSymbolInput) (*mcp.CallToolResult, FindSymbolOutput, error) {
		return nil, FindSymbolOutput{
			Query:   in.Query,
			Results: s.findSymbols(in.Query, in.Limit),
		}, nil
	})

	mcp.AddTool(s.Server, &mcp.Tool{
		Name:        "php_explain_symbol",
		Description: "Explain a PHP symbol by FQN, including members, inheritance, and interfaces where applicable.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in ExplainSymbolInput) (*mcp.CallToolResult, SymbolExplanation, error) {
		sym := s.runtime().Workspace.Index.Lookup(in.FQN)
		if sym == nil {
			return nil, SymbolExplanation{}, fmt.Errorf("symbol %q not found", in.FQN)
		}
		return nil, s.explainSymbol(sym), nil
	})

	mcp.AddTool(s.Server, &mcp.Tool{
		Name:        "php_find_references",
		Description: "Find references for a PHP symbol by FQN." + rangeUnits,
	}, func(_ context.Context, _ *mcp.CallToolRequest, in FindReferencesInput) (*mcp.CallToolResult, FindReferencesOutput, error) {
		refs, err := s.findReferences(in.FQN)
		if err != nil {
			return nil, FindReferencesOutput{}, err
		}
		return nil, FindReferencesOutput{FQN: in.FQN, References: refs}, nil
	})

	mcp.AddTool(s.Server, &mcp.Tool{
		Name:        "php_diagnostics",
		Description: "Run native in-process diagnostics for one PHP file or the indexed project. Excludes external tools like PHPStan and Pint." + rangeUnits,
	}, func(_ context.Context, _ *mcp.CallToolRequest, in DiagnosticsInput) (*mcp.CallToolResult, DiagnosticsOutput, error) {
		out, err := s.projectDiagnostics(in.Path)
		if err != nil {
			return nil, DiagnosticsOutput{}, err
		}
		return nil, out, nil
	})

	mcp.AddTool(s.Server, &mcp.Tool{
		Name:        reindexTool,
		Description: "Rebuild the MCP workspace snapshot and atomically swap it into service.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, ReindexOutput, error) {
		out, err := s.Reindex(ctx)
		if err != nil {
			return nil, ReindexOutput{}, err
		}
		return nil, out, nil
	})

	mcp.AddTool(s.Server, &mcp.Tool{
		Name:        "db_list_tables",
		Description: "List tables from the normalized live database schema snapshot.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, ListTablesOutput, error) {
		schema := s.runtime().Workspace.Schema
		if schema == nil {
			return nil, ListTablesOutput{Tables: []string{}}, nil
		}
		return nil, ListTablesOutput{
			Connection: schema.Connection,
			Database:   schema.Database,
			Source:     schema.Source,
			Connected:  schema.Connected,
			Caveat:     schema.Caveat,
			Tables:     sortedStrings(schema.TableNames()),
		}, nil
	})

	mcp.AddTool(s.Server, &mcp.Tool{
		Name:        "db_describe_table",
		Description: "Describe a live database table using the normalized schema snapshot.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in DescribeTableInput) (*mcp.CallToolResult, DescribeTableOutput, error) {
		schema := s.runtime().Workspace.Schema
		if schema == nil {
			return nil, DescribeTableOutput{}, fmt.Errorf("database schema is unavailable")
		}
		table := schema.Table(in.Name)
		if table == nil {
			return nil, DescribeTableOutput{}, fmt.Errorf("table %q not found", in.Name)
		}
		out := DescribeTableOutput{
			Connection: schema.Connection,
			Database:   schema.Database,
			Source:     schema.Source,
			Connected:  schema.Connected,
			Caveat:     schema.Caveat,
			Table:      table,
		}
		return nil, out, nil
	})

	mcp.AddTool(s.Server, &mcp.Tool{
		Name:        "db_find_column",
		Description: "Find a database column across all known tables in the normalized schema snapshot.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in FindColumnInput) (*mcp.CallToolResult, FindColumnOutput, error) {
		return nil, s.findColumn(in.Name), nil
	})

	if s.Framework == "laravel" {
		mcp.AddTool(s.Server, &mcp.Tool{
			Name:        "laravel_routes",
			Description: "List known Laravel route names and their definition locations." + rangeUnits,
		}, func(_ context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, LaravelRoutesOutput, error) {
			return nil, LaravelRoutesOutput{Routes: s.laravelRoutes()}, nil
		})

		mcp.AddTool(s.Server, &mcp.Tool{
			Name:        "laravel_route_to_controller",
			Description: "Best-effort Laravel route definition lookup by route name. Returns the route definition location; controller extraction is not available in the current index." + rangeUnits,
		}, func(_ context.Context, _ *mcp.CallToolRequest, in LaravelRouteInput) (*mcp.CallToolResult, *LaravelRouteRecord, error) {
			record := s.findLaravelRoute(in.Name)
			if record == nil {
				return nil, nil, fmt.Errorf("route %q not found", in.Name)
			}
			return nil, record, nil
		})

		mcp.AddTool(s.Server, &mcp.Tool{
			Name:        "laravel_model_schema",
			Description: "Describe a Laravel Eloquent model: its resolved table, relations, and the members the project declares (columns, casts, accessors, relations, scopes, methods). Members inherited from the framework and other packages are only counted, unless `includeInherited` is true.",
		}, func(_ context.Context, _ *mcp.CallToolRequest, in LaravelModelInput) (*mcp.CallToolResult, LaravelModelSchemaOutput, error) {
			out, err := s.laravelModelSchema(in.FQN, in.IncludeInherited)
			if err != nil {
				return nil, LaravelModelSchemaOutput{}, err
			}
			return nil, out, nil
		})
	}

	mcp.AddTool(s.Server, &mcp.Tool{
		Name:        "php_coverage",
		Description: "Read test coverage from the Clover report your tests last wrote; never runs tests. With `path`, returns that file's uncovered lines and its untested and partly tested methods. Without it, returns project totals and the least covered files.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in PhpCoverageInput) (*mcp.CallToolResult, PhpCoverageOutput, error) {
		return nil, s.phpCoverage(in.Path), nil
	})

	// php_container_bindings is framework-agnostic: it surfaces resolved DI
	// container bindings for both Laravel and Symfony workspaces.
	mcp.AddTool(s.Server, &mcp.Tool{
		Name:        "php_container_bindings",
		Description: "List resolved DI container bindings (interface→concrete, singleton, source, alias, tags). Optional `class` returns that class's resolved constructor injection.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in PhpContainerBindingsInput) (*mcp.CallToolResult, PhpContainerBindingsOutput, error) {
		return nil, s.phpContainerBindings(in.Class), nil
	})

	if config.FeatureFramework(s.Framework) == "symfony" {
		mcp.AddTool(s.Server, &mcp.Tool{
			Name:        "symfony_routes",
			Description: "List known Symfony route names, paths, and declaration file locations." + rangeUnits,
		}, func(_ context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, SymfonyRoutesOutput, error) {
			return nil, SymfonyRoutesOutput{Routes: s.symfonyRoutes()}, nil
		})

		mcp.AddTool(s.Server, &mcp.Tool{
			Name:        "symfony_route_to_controller",
			Description: "Look up a Symfony route by name and return its declaration location." + rangeUnits,
		}, func(_ context.Context, _ *mcp.CallToolRequest, in SymfonyRouteInput) (*mcp.CallToolResult, *SymfonyRouteRecord, error) {
			record := s.findSymfonyRoute(in.Name)
			if record == nil {
				return nil, nil, fmt.Errorf("route %q not found", in.Name)
			}
			return nil, record, nil
		})
	}

}
