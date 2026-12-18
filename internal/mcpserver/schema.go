package mcpserver

import (
	"slices"
	"sort"

	"github.com/Tusk-PHP/lsp/internal/models"
)

type ListTablesOutput struct {
	Connection string   `json:"connection,omitempty"`
	Database   string   `json:"database,omitempty"`
	Source     string   `json:"source,omitempty"`
	Connected  bool     `json:"connected"`
	Caveat     string   `json:"caveat,omitempty"`
	Tables     []string `json:"tables"`
}

type DescribeTableInput struct {
	Name string `json:"name" jsonschema:"database table name"`
}

type DescribeTableOutput struct {
	Connection string              `json:"connection,omitempty"`
	Database   string              `json:"database,omitempty"`
	Source     string              `json:"source,omitempty"`
	Connected  bool                `json:"connected"`
	Caveat     string              `json:"caveat,omitempty"`
	Table      *models.SchemaTable `json:"table,omitempty"`
}

type FindColumnInput struct {
	Name string `json:"name" jsonschema:"column name"`
}

type ColumnMatch struct {
	Table  string              `json:"table"`
	Column models.SchemaColumn `json:"column"`
}

type FindColumnOutput struct {
	Connection string        `json:"connection,omitempty"`
	Database   string        `json:"database,omitempty"`
	Source     string        `json:"source,omitempty"`
	Connected  bool          `json:"connected"`
	Caveat     string        `json:"caveat,omitempty"`
	Matches    []ColumnMatch `json:"matches"`
}

type CompactSchemaDocument struct {
	Source     string                       `json:"source"`
	Connection string                       `json:"connection,omitempty"`
	Database   string                       `json:"database,omitempty"`
	Connected  bool                         `json:"connected"`
	Caveat     string                       `json:"caveat,omitempty"`
	Tables     map[string]map[string]string `json:"tables"`
}

func (s *Service) findColumn(name string) FindColumnOutput {
	schema := s.runtime().Workspace.Schema
	out := FindColumnOutput{}
	if schema == nil {
		return out
	}
	out.Connection = schema.Connection
	out.Database = schema.Database
	out.Source = schema.Source
	out.Connected = schema.Connected
	out.Caveat = schema.Caveat
	for _, table := range schema.Tables {
		for _, col := range table.Columns {
			if col.Name == name {
				out.Matches = append(out.Matches, ColumnMatch{Table: table.Name, Column: col})
			}
		}
	}
	return out
}

func compactSchema(schema *models.Schema) map[string]map[string]string {
	if schema == nil {
		return map[string]map[string]string{}
	}
	out := make(map[string]map[string]string, len(schema.Tables))
	for _, table := range schema.Tables {
		cols := make(map[string]string, len(table.Columns))
		for _, col := range table.Columns {
			typeName := col.DataType
			if col.IsNullable {
				typeName += "?"
			}
			cols[col.Name] = typeName
		}
		out[table.Name] = cols
	}
	return out
}

func compactSchemaDocument(schema *models.Schema) CompactSchemaDocument {
	doc := CompactSchemaDocument{
		Source: schemaSource(schema),
		Tables: compactSchema(schema),
	}
	if schema != nil {
		doc.Connection = schema.Connection
		doc.Database = schema.Database
		doc.Connected = schema.Connected
		doc.Caveat = schema.Caveat
	}
	return doc
}

func compactSchemaTableNames(schema *models.Schema) []string {
	if schema == nil {
		return nil
	}
	return schema.TableNames()
}

func schemaSource(schema *models.Schema) string {
	if schema == nil || schema.Source == "" {
		return models.SchemaSourceNone
	}
	return schema.Source
}

func sortedStrings(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	out := slices.Clone(items)
	sort.Strings(out)
	return out
}
