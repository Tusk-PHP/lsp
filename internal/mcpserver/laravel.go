package mcpserver

import (
	"fmt"
	"sort"

	frameworklaravel "github.com/Tusk-PHP/lsp/internal/framework/laravel"
	"github.com/Tusk-PHP/lsp/internal/models"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

type LaravelRouteRecord struct {
	Name              string          `json:"name"`
	Path              string          `json:"path,omitempty"`
	URI               string          `json:"uri"`
	Range             protocol.Range  `json:"range"`
	TargetKind        string          `json:"targetKind,omitempty"`
	Target            string          `json:"target,omitempty"`
	HandlerFQN        string          `json:"handlerFqn,omitempty"`
	HandlerMethod     string          `json:"handlerMethod,omitempty"`
	HandlerDefinition *SymbolMatch    `json:"handlerDefinition,omitempty"`
	HandlerRange      *protocol.Range `json:"handlerRange,omitempty"`
}

type LaravelRoutesOutput struct {
	Routes []LaravelRouteRecord `json:"routes"`
}

type LaravelRouteInput struct {
	Name string `json:"name" jsonschema:"Laravel route name"`
}

type LaravelModelInput struct {
	FQN              string `json:"fqn" jsonschema:"fully qualified Laravel model class"`
	IncludeInherited bool   `json:"includeInherited,omitempty" jsonschema:"also list the members the model inherits from the framework and other packages (hundreds); default false"`
}

// LaravelModelSchemaOutput describes a model. Members, which MemberCount
// counts, leaves out the InheritedMemberCount members declared in Composer
// packages unless the call asks for them.
type LaravelModelSchemaOutput struct {
	Model                *SymbolMatch          `json:"model,omitempty"`
	TableName            string                `json:"tableName,omitempty"`
	Table                *models.SchemaTable   `json:"table,omitempty"`
	Members              []SymbolMember        `json:"members,omitempty"`
	MemberCount          int                   `json:"memberCount,omitempty"`
	InheritedMemberCount int                   `json:"inheritedMemberCount,omitempty"`
	Relations            []ModelRelationRecord `json:"relations,omitempty"`
}

// ModelRelationRecord is a single resolved Eloquent/Doctrine relation declared
// on a model, returned by the laravel_model_schema MCP tool.
type ModelRelationRecord struct {
	Method      string `json:"method"`
	Kind        string `json:"kind"`
	Target      string `json:"target,omitempty"`
	Cardinality string `json:"cardinality,omitempty"`
}

func (s *Service) laravelRoutes() []LaravelRouteRecord {
	ws := s.runtime().Workspace
	if ws.RouteIndex == nil {
		return nil
	}
	routes := ws.RouteIndex.All()
	out := make([]LaravelRouteRecord, 0, len(routes))
	for _, route := range routes {
		out = append(out, LaravelRouteRecord{
			Name:              route.Name,
			Path:              route.Path,
			URI:               route.URI,
			Range:             route.Range,
			TargetKind:        route.TargetKind,
			Target:            route.Target,
			HandlerFQN:        route.HandlerFQN,
			HandlerMethod:     route.HandlerMethod,
			HandlerDefinition: s.routeHandlerSymbol(&route),
			HandlerRange:      s.routeHandlerRange(&route),
		})
	}
	return out
}

func (s *Service) findLaravelRoute(name string) *LaravelRouteRecord {
	ws := s.runtime().Workspace
	if ws.RouteIndex == nil {
		return nil
	}
	route := ws.RouteIndex.Find(name)
	if route == nil {
		return nil
	}
	return &LaravelRouteRecord{
		Name:              route.Name,
		Path:              route.Path,
		URI:               route.URI,
		Range:             route.Range,
		TargetKind:        route.TargetKind,
		Target:            route.Target,
		HandlerFQN:        route.HandlerFQN,
		HandlerMethod:     route.HandlerMethod,
		HandlerDefinition: s.routeHandlerSymbol(route),
		HandlerRange:      s.routeHandlerRange(route),
	}
}

func (s *Service) laravelModelSchema(fqn string, includeInherited bool) (LaravelModelSchemaOutput, error) {
	ws := s.runtime().Workspace
	sym := ws.Index.Lookup(fqn)
	if sym == nil {
		return LaravelModelSchemaOutput{}, fmt.Errorf("model %q not found", fqn)
	}
	tableName := models.ResolveModelTableName(ws.Index, sym)
	all := ws.Index.GetClassMembers(sym.FQN)
	listed := make([]*symbols.Symbol, 0, len(all))
	inherited := 0
	for _, m := range all {
		fromPackage := m.ParentFQN != sym.FQN && m.Source == symbols.SourceVendor
		if fromPackage {
			inherited++
		}
		if !fromPackage || includeInherited {
			listed = append(listed, m)
		}
	}
	out := LaravelModelSchemaOutput{
		Model:                ptrSymbolMatch(toSymbolMatch(sym)),
		TableName:            tableName,
		Members:              memberList(listed),
		MemberCount:          len(listed),
		InheritedMemberCount: inherited,
	}
	if ws.Schema != nil {
		out.Table = ws.Schema.Table(tableName)
	}
	for _, rel := range models.ModelRelationsOf(ws.Index, s.RootPath, s.Framework, fqn) {
		out.Relations = append(out.Relations, ModelRelationRecord{
			Method:      rel.MethodName,
			Kind:        rel.RelationType,
			Target:      rel.TargetModel,
			Cardinality: rel.Cardinality,
		})
	}
	return out, nil
}

func (s *Service) laravelModels() []map[string]any {
	ws := s.runtime().Workspace
	modelsList := ws.Index.GetDescendants(frameworklaravel.EloquentModel)
	sort.Slice(modelsList, func(i, j int) bool { return modelsList[i].FQN < modelsList[j].FQN })
	out := make([]map[string]any, 0, len(modelsList))
	for _, model := range modelsList {
		record := map[string]any{
			"symbol":    toSymbolMatch(model),
			"tableName": models.ResolveModelTableName(ws.Index, model),
		}
		out = append(out, record)
	}
	return out
}

func routeCount(index *frameworklaravel.RouteIndex) int {
	if index == nil {
		return 0
	}
	return len(index.Names())
}

func (s *Service) routeHandlerSymbol(route *frameworklaravel.RouteName) *SymbolMatch {
	ws := s.runtime().Workspace
	if route == nil {
		return nil
	}
	if route.HandlerMethod != "" {
		if sym := ws.Index.Lookup(route.HandlerFQN + "::" + route.HandlerMethod); sym != nil {
			match := toSymbolMatch(sym)
			return &match
		}
	}
	if route.HandlerFQN != "" {
		if sym := ws.Index.Lookup(route.HandlerFQN); sym != nil {
			match := toSymbolMatch(sym)
			return &match
		}
	}
	return nil
}

func (s *Service) routeHandlerRange(route *frameworklaravel.RouteName) *protocol.Range {
	ws := s.runtime().Workspace
	if route == nil {
		return nil
	}
	if route.HandlerMethod != "" {
		if sym := ws.Index.Lookup(route.HandlerFQN + "::" + route.HandlerMethod); sym != nil {
			rng := sym.Range
			return &rng
		}
	}
	if route.HandlerFQN != "" {
		if sym := ws.Index.Lookup(route.HandlerFQN); sym != nil {
			rng := sym.Range
			return &rng
		}
	}
	return nil
}
