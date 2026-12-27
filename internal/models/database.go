package models

import (
	"fmt"
	"log"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Tusk-PHP/lsp/internal/config"
	frameworklaravel "github.com/Tusk-PHP/lsp/internal/framework/laravel"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/lsp/internal/types"
)

// defaultConnectTimeout is the fallback when no config is provided.
const defaultConnectTimeout = 5 * time.Second

// SchemaColumn represents a single column from the database schema.
type SchemaColumn struct {
	Name       string `json:"name"`
	DataType   string `json:"dataType"`
	IsNullable bool   `json:"isNullable"`
	ColumnType string `json:"columnType"` // full type, e.g. "tinyint(1)"
}

// SchemaTable represents a database table and its columns.
type SchemaTable struct {
	Name    string         `json:"name"`
	Columns []SchemaColumn `json:"columns"`
}

// Schema is a normalized read model of the live database schema.
type Schema struct {
	Source     string        `json:"source"`
	Connection string        `json:"connection"`
	Database   string        `json:"database"`
	Connected  bool          `json:"connected"`
	Caveat     string        `json:"caveat,omitempty"`
	Tables     []SchemaTable `json:"tables"`
}

const (
	SchemaSourceLive       = "live"
	SchemaSourceMigrations = "migrations"
	SchemaSourceNone       = "none"
)

// SchemaCache holds cached schema results per table.
type SchemaCache struct {
	mu     sync.RWMutex
	tables map[string][]SchemaColumn // tableName → columns
}

func NewSchemaCache() *SchemaCache {
	return &SchemaCache{tables: make(map[string][]SchemaColumn)}
}

func (sc *SchemaCache) Get(table string) ([]SchemaColumn, bool) {
	sc.mu.RLock()
	defer sc.mu.RUnlock()
	cols, ok := sc.tables[table]
	return cols, ok
}

func (sc *SchemaCache) Set(table string, cols []SchemaColumn) {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	sc.tables[table] = cols
}

func (sc *SchemaCache) Invalidate() {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	sc.tables = make(map[string][]SchemaColumn)
}

// SQL type → PHP type mapping.
var sqlTypeMap = map[string]string{
	"varchar":    "string",
	"char":       "string",
	"text":       "string",
	"tinytext":   "string",
	"mediumtext": "string",
	"longtext":   "string",
	"enum":       "string",
	"set":        "string",
	"int":        "int",
	"integer":    "int",
	"bigint":     "int",
	"smallint":   "int",
	"tinyint":    "int",
	"mediumint":  "int",
	"serial":     "int",
	"bigserial":  "int",
	"decimal":    "string",
	"numeric":    "string",
	"float":      "float",
	"double":     "float",
	"real":       "float",
	"datetime":   "\\DateTimeInterface",
	"timestamp":  "\\DateTimeInterface",
	"date":       "\\DateTimeInterface",
	"time":       "string",
	"json":       "array",
	"jsonb":      "array",
	"blob":       "string",
	"binary":     "string",
	"varbinary":  "string",
	"bytea":      "string",
	"uuid":       "string",
	"boolean":    "bool",
	"bool":       "bool",
}

// tinyint(1) detection pattern
var tinyint1Re = regexp.MustCompile(`(?i)tinyint\(\s*1\s*\)`)

// mapSQLTypeToPhp converts a SQL column type to PHP type.
func mapSQLTypeToPhp(dataType, columnType string) string {
	dt := strings.ToLower(dataType)
	// tinyint(1) is a boolean in PHP
	if dt == "tinyint" && tinyint1Re.MatchString(columnType) {
		return "bool"
	}
	if phpType, ok := sqlTypeMap[dt]; ok {
		return phpType
	}
	return "mixed"
}

// AnalyzeDatabaseSchema connects to the project's database and injects virtual
// properties for model/entity columns discovered from the schema.
func AnalyzeDatabaseSchema(index *symbols.Index, rootPath, framework string, cfg *config.Config, logger *log.Logger, cache *SchemaCache) {
	schema, err := ScanSchema(rootPath, framework, cfg, logger, cache)
	if err != nil || schema == nil {
		return
	}

	InjectDatabaseSchema(index, rootPath, framework, schema)
}

// InjectDatabaseSchema injects virtual members from a normalized schema into
// framework model/entity symbols. It does not perform any database I/O.
func InjectDatabaseSchema(index *symbols.Index, rootPath, framework string, schema *Schema) {
	if schema == nil {
		return
	}

	switch config.FeatureFramework(framework) {
	case "laravel":
		injectLaravelSchemaProperties(index, schema)
	case "symfony":
		injectSymfonySchemaProperties(index, schema, rootPath)
	}
}

// ScanSchema connects to the project's configured database and returns a
// normalized schema snapshot without mutating the symbol index.
func ScanSchema(rootPath, framework string, cfg *config.Config, logger *log.Logger, cache *SchemaCache) (*Schema, error) {
	if cfg != nil && !cfg.IsDatabaseEnabled() {
		return &Schema{Source: SchemaSourceNone, Caveat: "database introspection disabled"}, nil
	}

	dbCfg := resolveDatabaseConfig(rootPath, framework)
	mode := "auto"
	if cfg != nil {
		mode = cfg.DatabaseSourceMode()
	}

	timeout := defaultConnectTimeout
	if cfg != nil {
		timeout = cfg.DatabaseConnectTimeout()
	}

	base := &Schema{Source: SchemaSourceNone}
	if dbCfg != nil {
		base.Connection = dbCfg.Driver
		base.Database = dbCfg.Database
	}

	if mode != "migrations" && dbCfg != nil && dbCfg.Database != "" {
		schema, err := scanLiveSchema(dbCfg, timeout, cache, logger)
		if err == nil {
			return schema, nil
		}
		if logger != nil {
			logger.Printf("Live database schema not read (%v); using the fallback sources", err)
		}
		if mode == "live" {
			base.Caveat = "live database unavailable"
			return base, nil
		}
	}

	if framework == "laravel" && mode != "live" {
		if schema := ScanMigrationSchema(rootPath); schema != nil {
			schema.Connection = base.Connection
			schema.Database = base.Database
			return schema, nil
		}
	}
	if base.Caveat == "" {
		base.Caveat = "no live database or migration-derived schema available"
	}
	return base, nil
}

func resolveDatabaseConfig(rootPath, framework string) *config.DatabaseConfig {
	var cfg *config.DatabaseConfig
	switch config.FeatureFramework(framework) {
	case "laravel":
		cfg = config.ParseLaravelDatabaseConfig(rootPath)
	case "symfony":
		cfg = config.ParseSymfonyDatabaseConfig(rootPath)
	}
	if cfg != nil && cfg.Driver == "sqlite" && !isLocalSQLiteFile(cfg.Database, rootPath) {
		return nil
	}
	return cfg
}

// isLocalSQLiteFile reports whether database names a file of this machine and
// nothing else. The driver takes more than a path: it runs what follows a `?`
// as settings, and SQLite reads one that starts with `file:` as a URI, whose
// escapes and host can hide another machine's.
func isLocalSQLiteFile(database, rootPath string) bool {
	isURI := len(database) >= 5 && strings.EqualFold(database[:5], "file:") // not a PHP name
	return !isURI && !strings.ContainsAny(database, "?\x00") && !symbols.OnOtherMachine(database, rootPath)
}

func (s *Schema) Table(name string) *SchemaTable {
	if s == nil || name == "" {
		return nil
	}
	for i := range s.Tables {
		if s.Tables[i].Name == name {
			return &s.Tables[i]
		}
	}
	return nil
}

func (s *Schema) TableNames() []string {
	if s == nil {
		return nil
	}
	names := make([]string, 0, len(s.Tables))
	for _, table := range s.Tables {
		names = append(names, table.Name)
	}
	return names
}

// injectLaravelSchemaProperties resolves table names for Laravel models and injects columns.
func injectLaravelSchemaProperties(index *symbols.Index, schema *Schema) {
	models := index.GetDescendants(frameworklaravel.EloquentModel)
	for _, model := range models {
		tableName := ResolveModelTableName(index, model)
		if tableName == "" {
			continue
		}

		table := schema.Table(tableName)
		if table == nil {
			continue
		}
		injectColumnsAsProperties(index, model, table.Columns)
	}
}

// injectSymfonySchemaProperties resolves table names for Doctrine entities and injects columns.
func injectSymfonySchemaProperties(index *symbols.Index, schema *Schema, rootPath string) {
	uris := index.GetAllFileURIs()
	for _, uri := range uris {
		injectDoctrineSchemaSource(index, schema, uri, index.GetFileSource(uri))
	}
}

// injectDoctrineSchemaSource adds the schema's columns to the Doctrine
// entities declared in source, one file's text.
func injectDoctrineSchemaSource(index *symbols.Index, schema *Schema, uri, content string) {
	for _, entity := range doctrineEntitiesIn(content, index.GrammarOf(uri)) {
		sym := index.Lookup(entity.fqn)
		if sym == nil {
			continue
		}
		if table := schema.Table(entity.tableName()); table != nil {
			injectColumnsAsProperties(index, sym, table.Columns)
		}
	}
}

func injectColumnsAsProperties(index *symbols.Index, classSym *symbols.Symbol, cols []SchemaColumn) {
	var members []*symbols.Symbol
	for _, col := range cols {
		if m := columnMember(index, classSym, col.Name, mapSQLTypeToPhp(col.DataType, col.ColumnType), col.IsNullable,
			fmt.Sprintf("%s %s — %s", frameworklaravel.DatabaseColumnDoc, col.DataType, col.ColumnType)); m != nil {
			members = append(members, m)
		}
	}
	index.AddVirtualMembers(classSym.FQN, members)
}

// columnMember returns the virtual property for the column name, to add to
// class with AddVirtualMembers, or nil when class already has that property.
// A property an attribute cast gave it keeps the cast's type, made nullable
// when the column is: Eloquent casts null to null. An accessor's property is
// replaced by one that says it is over a column.
func columnMember(index *symbols.Index, class *symbols.Symbol, name, phpType string, nullable bool, doc string) *symbols.Symbol {
	fqn := class.FQN + "::$" + name
	if existing := index.Lookup(fqn); existing != nil {
		if nullable && isCastProperty(existing) {
			index.SetPropertyType(fqn, nullableType(existing.Type.Text()))
		}
		if frameworklaravel.IsAccessorProperty(existing) && !frameworklaravel.IsColumnProperty(existing) {
			index.RemoveVirtualMember(fqn)
			overColumn := *existing
			overColumn.DocComment += frameworklaravel.AccessorColumnDocSuffix
			return &overColumn
		}
		return nil
	}
	return &symbols.Symbol{
		Name:       "$" + name,
		FQN:        fqn,
		Kind:       symbols.KindProperty,
		URI:        class.URI,
		Visibility: symbols.VisibilityPublic,
		Type:       types.Share(ifNullable(phpType, nullable)),
		Flags:      symbols.FlagVirtual,
		DocComment: doc,
	}
}

func ifNullable(phpType string, nullable bool) string {
	if !nullable {
		return phpType
	}
	return nullableType(phpType)
}

// nullableType is phpType or null.
func nullableType(phpType string) string {
	rt := resolve.TypeOf(types.Share(phpType))
	if rt.IsEmpty() || rt.Nullable || rt.FQN == "mixed" || rt.FQN == "null" {
		return phpType
	}
	switch {
	case len(rt.Union) > 0:
		return phpType + "|null"
	case len(rt.Intersection) > 0:
		return "(" + phpType + ")|null"
	default:
		return "?" + phpType
	}
}

// ResolveModelTableName determines the database table name for a Laravel Eloquent model.
func ResolveModelTableName(index *symbols.Index, model *symbols.Symbol) string {
	if tableProp := index.Lookup(model.FQN + "::$table"); tableProp != nil {
		if table, ok := parser.StringLiteral(tableProp.Value()); ok && table != "" {
			return table
		}
	}
	return pluralize(frameworklaravel.Snake(model.Name))
}

// pluralize applies simple English pluralization rules.
func pluralize(s string) string {
	if s == "" {
		return s
	}
	if strings.HasSuffix(s, "y") && len(s) > 1 && !isVowel(s[len(s)-2]) {
		return s[:len(s)-1] + "ies"
	}
	if strings.HasSuffix(s, "s") || strings.HasSuffix(s, "sh") ||
		strings.HasSuffix(s, "ch") || strings.HasSuffix(s, "x") ||
		strings.HasSuffix(s, "z") {
		return s + "es"
	}
	return s + "s"
}

func isVowel(b byte) bool {
	switch b {
	case 'a', 'e', 'i', 'o', 'u':
		return true
	}
	return false
}
