package mcpserver

import (
	"sort"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/protocol"
)

type PhpContainerBindingsInput struct {
	Class string `json:"class,omitempty" jsonschema:"optional fully qualified class to resolve constructor injection for"`
}

// ContainerBindingRecord is a single resolved DI container binding returned by
// the php_container_bindings MCP tool.
type ContainerBindingRecord struct {
	Abstract      string         `json:"abstract"`
	Concrete      string         `json:"concrete,omitempty"`
	Singleton     bool           `json:"singleton,omitempty"`
	Source        string         `json:"source,omitempty"`
	Alias         string         `json:"alias,omitempty"`
	Tags          []string       `json:"tags,omitempty"`
	DefinitionURI string         `json:"definitionUri,omitempty"`
	Range         protocol.Range `json:"range"`
}

// ConstructorInjectionRecord describes one resolved constructor parameter for a
// class, returned by the php_container_bindings MCP tool when `class` is set.
type ConstructorInjectionRecord struct {
	ParamName        string `json:"paramName"`
	TypeHint         string `json:"typeHint,omitempty"`
	ResolvedConcrete string `json:"resolvedConcrete,omitempty"`
	IsSingleton      bool   `json:"isSingleton,omitempty"`
	AutowireKind     string `json:"autowireKind,omitempty"`
	AutowireValue    string `json:"autowireValue,omitempty"`
}

type PhpContainerBindingsOutput struct {
	Bindings  []ContainerBindingRecord     `json:"bindings"`
	Injection []ConstructorInjectionRecord `json:"injection,omitempty"`
}

func (s *Service) phpContainerBindings(class string) PhpContainerBindingsOutput {
	ws := s.runtime().Workspace
	out := PhpContainerBindingsOutput{
		Bindings: []ContainerBindingRecord{},
	}
	if ws.Container == nil {
		return out
	}
	rawBindings := ws.Container.GetBindings()
	keys := make([]string, 0, len(rawBindings))
	for k := range rawBindings {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, abstract := range keys {
		b := rawBindings[abstract]
		out.Bindings = append(out.Bindings, ContainerBindingRecord{
			Abstract:      b.Abstract,
			Concrete:      b.Concrete,
			Singleton:     b.Singleton,
			Source:        b.Source,
			Alias:         b.Alias,
			Tags:          b.Tags,
			DefinitionURI: b.DefinitionURI,
			Range:         b.Definition,
		})
	}
	if class != "" {
		deps := ws.Container.AnalyzeConstructorInjection(class)
		out.Injection = make([]ConstructorInjectionRecord, 0, len(deps))
		for _, dep := range deps {
			out.Injection = append(out.Injection, ConstructorInjectionRecord{
				ParamName:        strings.TrimPrefix(dep.ParamName, "$"),
				TypeHint:         dep.TypeHint,
				ResolvedConcrete: dep.ResolvedConcrete,
				IsSingleton:      dep.IsSingleton,
				AutowireKind:     dep.AutowireKind,
				AutowireValue:    dep.AutowireValue,
			})
		}
	}
	return out
}
