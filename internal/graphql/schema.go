package graphqlapi

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/graphql-go/graphql"
	"github.com/graphql-go/graphql/language/ast"
	"github.com/semay-cli/db-introspect/internal/db"
	"github.com/semay-cli/db-introspect/internal/introspect"
)

type API struct {
	database *db.Database
	metadata *introspect.Service
	maxPage  int
	schema   graphql.Schema
}

func New(database *db.Database, metadata *introspect.Service, maxPageSize int) (*API, error) {
	api := &API{database: database, metadata: metadata, maxPage: maxPageSize}
	jsonScalar := newJSONScalar()

	foreignKeyType := graphql.NewObject(graphql.ObjectConfig{Name: "ForeignKey", Fields: graphql.Fields{
		"columnName":       &graphql.Field{Type: graphql.NewNonNull(graphql.String)},
		"referencedSchema": &graphql.Field{Type: graphql.NewNonNull(graphql.String)},
		"referencedTable":  &graphql.Field{Type: graphql.NewNonNull(graphql.String)},
		"referencedColumn": &graphql.Field{Type: graphql.NewNonNull(graphql.String)},
	}})
	columnType := graphql.NewObject(graphql.ObjectConfig{Name: "Column", Fields: graphql.Fields{
		"name":       &graphql.Field{Type: graphql.NewNonNull(graphql.String)},
		"dataType":   &graphql.Field{Type: graphql.NewNonNull(graphql.String)},
		"nullable":   &graphql.Field{Type: graphql.NewNonNull(graphql.Boolean)},
		"primaryKey": &graphql.Field{Type: graphql.NewNonNull(graphql.Boolean)},
		"ordinal":    &graphql.Field{Type: graphql.NewNonNull(graphql.Int)},
	}})
	tableType := graphql.NewObject(graphql.ObjectConfig{Name: "Table", Fields: graphql.Fields{
		"schema":      &graphql.Field{Type: graphql.NewNonNull(graphql.String)},
		"name":        &graphql.Field{Type: graphql.NewNonNull(graphql.String)},
		"kind":        &graphql.Field{Type: graphql.NewNonNull(graphql.String)},
		"columns":     &graphql.Field{Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(columnType)))},
		"foreignKeys": &graphql.Field{Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(foreignKeyType)))},
	}})
	schemaType := graphql.NewObject(graphql.ObjectConfig{Name: "DatabaseSchema", Fields: graphql.Fields{
		"name":   &graphql.Field{Type: graphql.NewNonNull(graphql.String)},
		"tables": &graphql.Field{Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(tableType)))},
	}})
	rowFieldType := graphql.NewObject(graphql.ObjectConfig{Name: "RowField", Fields: graphql.Fields{
		"name":     &graphql.Field{Type: graphql.NewNonNull(graphql.String)},
		"dataType": &graphql.Field{Type: graphql.NewNonNull(graphql.String)},
		"isNull":   &graphql.Field{Type: graphql.NewNonNull(graphql.Boolean)},
		"value":    &graphql.Field{Type: jsonScalar},
	}})
	rowType := graphql.NewObject(graphql.ObjectConfig{Name: "Row", Fields: graphql.Fields{
		"fields": &graphql.Field{Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(rowFieldType)))},
	}})
	rowResultType := graphql.NewObject(graphql.ObjectConfig{Name: "RowResult", Fields: graphql.Fields{
		"columns":  &graphql.Field{Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(columnType)))},
		"rows":     &graphql.Field{Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(rowType)))},
		"returned": &graphql.Field{Type: graphql.NewNonNull(graphql.Int)},
		"limit":    &graphql.Field{Type: graphql.NewNonNull(graphql.Int)},
		"offset":   &graphql.Field{Type: graphql.NewNonNull(graphql.Int)},
		"hasMore":  &graphql.Field{Type: graphql.NewNonNull(graphql.Boolean)},
	}})

	operatorType := graphql.NewEnum(graphql.EnumConfig{Name: "FilterOperator", Values: graphql.EnumValueConfigMap{
		"EQ": {Value: "EQ"}, "NE": {Value: "NE"}, "GT": {Value: "GT"}, "GTE": {Value: "GTE"},
		"LT": {Value: "LT"}, "LTE": {Value: "LTE"}, "LIKE": {Value: "LIKE"}, "ILIKE": {Value: "ILIKE"},
		"IN": {Value: "IN"}, "IS_NULL": {Value: "IS_NULL"}, "IS_NOT_NULL": {Value: "IS_NOT_NULL"},
	}})
	directionType := graphql.NewEnum(graphql.EnumConfig{Name: "SortDirection", Values: graphql.EnumValueConfigMap{
		"ASC": {Value: "ASC"}, "DESC": {Value: "DESC"},
	}})
	filterInput := graphql.NewInputObject(graphql.InputObjectConfig{Name: "FilterInput", Fields: graphql.InputObjectConfigFieldMap{
		"column":   &graphql.InputObjectFieldConfig{Type: graphql.NewNonNull(graphql.String)},
		"operator": &graphql.InputObjectFieldConfig{Type: graphql.NewNonNull(operatorType)},
		"value":    &graphql.InputObjectFieldConfig{Type: jsonScalar},
	}})
	sortInput := graphql.NewInputObject(graphql.InputObjectConfig{Name: "OrderByInput", Fields: graphql.InputObjectConfigFieldMap{
		"column":    &graphql.InputObjectFieldConfig{Type: graphql.NewNonNull(graphql.String)},
		"direction": &graphql.InputObjectFieldConfig{Type: graphql.NewNonNull(directionType)},
	}})

	queryType := graphql.NewObject(graphql.ObjectConfig{Name: "Query", Fields: graphql.Fields{
		"schemas": &graphql.Field{Type: graphql.NewNonNull(graphql.NewList(graphql.NewNonNull(schemaType))), Args: graphql.FieldConfigArgument{
			"schema":  &graphql.ArgumentConfig{Type: graphql.String},
			"refresh": &graphql.ArgumentConfig{Type: graphql.Boolean},
		}, Resolve: api.resolveSchemas},
		"table": &graphql.Field{Type: tableType, Args: graphql.FieldConfigArgument{
			"schema": &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.String)},
			"name":   &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.String)},
		}, Resolve: api.resolveTable},
		"rows": &graphql.Field{Type: graphql.NewNonNull(rowResultType), Args: graphql.FieldConfigArgument{
			"schema":  &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.String)},
			"table":   &graphql.ArgumentConfig{Type: graphql.NewNonNull(graphql.String)},
			"columns": &graphql.ArgumentConfig{Type: graphql.NewList(graphql.NewNonNull(graphql.String))},
			"filters": &graphql.ArgumentConfig{Type: graphql.NewList(graphql.NewNonNull(filterInput))},
			"orderBy": &graphql.ArgumentConfig{Type: graphql.NewList(graphql.NewNonNull(sortInput))},
			"limit":   &graphql.ArgumentConfig{Type: graphql.Int, DefaultValue: maxPageSize},
			"offset":  &graphql.ArgumentConfig{Type: graphql.Int, DefaultValue: 0},
		}, Resolve: api.resolveRows},
	}})

	result, err := graphql.NewSchema(graphql.SchemaConfig{Query: queryType})
	if err != nil {
		return nil, fmt.Errorf("build GraphQL schema: %w", err)
	}
	api.schema = result
	return api, nil
}

func (a *API) Schema() graphql.Schema { return a.schema }

func (a *API) resolveSchemas(p graphql.ResolveParams) (interface{}, error) {
	schemaName, _ := p.Args["schema"].(string)
	refresh, _ := p.Args["refresh"].(bool)
	if schemaName != "" {
		schema, err := a.metadata.Schema(p.Context, schemaName, refresh)
		if err != nil {
			return nil, err
		}
		return []db.SchemaMetadata{*schema}, nil
	}
	snapshot, err := a.metadata.Snapshot(p.Context, refresh)
	if err != nil {
		return nil, fmt.Errorf("database introspection failed: %w", err)
	}
	return snapshot.Schemas, nil
}

func (a *API) resolveTable(p graphql.ResolveParams) (interface{}, error) {
	schema, _ := p.Args["schema"].(string)
	name, _ := p.Args["name"].(string)
	table, err := a.metadata.Table(p.Context, schema, name, false)
	if err != nil {
		return nil, err
	}
	return table, nil
}

func (a *API) resolveRows(p graphql.ResolveParams) (interface{}, error) {
	schemaName, _ := p.Args["schema"].(string)
	tableName, _ := p.Args["table"].(string)
	table, err := a.metadata.Table(p.Context, schemaName, tableName, false)
	if err != nil {
		return nil, err
	}

	selected, err := selectedColumns(table, p.Args["columns"])
	if err != nil {
		return nil, err
	}
	query, args, err := a.buildRowsQuery(table, selected, p.Args["filters"], p.Args["orderBy"], intArg(p.Args, "limit", a.maxPage), intArg(p.Args, "offset", 0))
	if err != nil {
		return nil, err
	}
	if err := db.ValidateReadOnlyStatement(query); err != nil {
		return nil, err
	}

	limit := intArg(p.Args, "limit", a.maxPage)
	offset := intArg(p.Args, "offset", 0)
	if limit < 1 || limit > a.maxPage {
		return nil, fmt.Errorf("limit must be between 1 and %d", a.maxPage)
	}
	if offset < 0 {
		return nil, fmt.Errorf("offset must be non-negative")
	}

	result := rowResult{Columns: selected, Limit: limit, Offset: offset}
	readErr := a.database.Read(p.Context, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(p.Context, query, args...)
		if err != nil {
			return fmt.Errorf("query rows: %w", err)
		}
		defer rows.Close()
		actualColumns, err := rows.Columns()
		if err != nil {
			return err
		}
		for rows.Next() {
			raw := make([]any, len(actualColumns))
			dest := make([]any, len(raw))
			for i := range raw {
				dest[i] = &raw[i]
			}
			if err := rows.Scan(dest...); err != nil {
				return err
			}
			row := row{Fields: make([]rowField, len(raw))}
			for i, value := range raw {
				row.Fields[i] = rowField{Name: actualColumns[i], DataType: selected[i].DataType, IsNull: value == nil, Value: normalizeValue(value)}
			}
			result.Rows = append(result.Rows, row)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		result.HasMore = len(result.Rows) == limit
		return nil
	})
	if readErr != nil {
		return nil, readErr
	}
	result.Returned = len(result.Rows)
	return result, nil
}

func (a *API) buildRowsQuery(table *db.TableMetadata, columns []db.ColumnMetadata, filters, orderBy interface{}, limit, offset int) (string, []any, error) {
	if limit < 1 || limit > a.maxPage {
		return "", nil, fmt.Errorf("limit must be between 1 and %d", a.maxPage)
	}
	if offset < 0 {
		return "", nil, fmt.Errorf("offset must be non-negative")
	}
	quote := a.database.Dialect.QuoteIdentifier
	parts := make([]string, len(columns))
	for i := range columns {
		parts[i] = quote(columns[i].Name)
	}
	query := "SELECT " + strings.Join(parts, ", ") + " FROM " + quote(table.Schema) + "." + quote(table.Name)
	args := make([]any, 0)
	where, whereArgs, err := buildFilters(table, filters, a.database.Dialect.Placeholder, a.database.Dialect.QuoteIdentifier, len(args)+1)
	if err != nil {
		return "", nil, err
	}
	if where != "" {
		query += " WHERE " + where
		args = append(args, whereArgs...)
	}
	ordering, err := buildOrdering(table, orderBy, quote)
	if err != nil {
		return "", nil, err
	}
	if ordering != "" {
		query += " ORDER BY " + ordering
	}
	query += " LIMIT " + a.database.Dialect.Placeholder(len(args)+1) + " OFFSET " + a.database.Dialect.Placeholder(len(args)+2)
	args = append(args, limit, offset)
	return query, args, nil
}

func selectedColumns(table *db.TableMetadata, raw interface{}) ([]db.ColumnMetadata, error) {
	if raw == nil {
		return append([]db.ColumnMetadata(nil), table.Columns...), nil
	}
	values, ok := raw.([]interface{})
	if !ok || len(values) == 0 {
		return nil, fmt.Errorf("columns must contain at least one column")
	}
	result := make([]db.ColumnMetadata, 0, len(values))
	seen := make(map[string]bool)
	for _, item := range values {
		name, ok := item.(string)
		if !ok {
			return nil, fmt.Errorf("column names must be strings")
		}
		if seen[name] {
			return nil, fmt.Errorf("column %q was selected more than once", name)
		}
		column, err := introspect.FindColumn(table, name)
		if err != nil {
			return nil, err
		}
		seen[name] = true
		result = append(result, *column)
	}
	return result, nil
}

func intArg(args map[string]interface{}, name string, fallback int) int {
	if value, ok := args[name].(int); ok {
		return value
	}
	return fallback
}

func normalizeValue(value interface{}) interface{} {
	switch typed := value.(type) {
	case []byte:
		return string(typed)
	case time.Time:
		return typed.UTC().Format(time.RFC3339Nano)
	default:
		return value
	}
}

func newJSONScalar() *graphql.Scalar {
	return graphql.NewScalar(graphql.ScalarConfig{
		Name:        "JSON",
		Description: "A JSON-compatible scalar for arbitrary SQL values.",
		Serialize:   normalizeValue,
		ParseValue:  func(value interface{}) interface{} { return value },
		ParseLiteral: func(valueAST ast.Value) interface{} {
			switch value := valueAST.(type) {
			case *ast.StringValue:
				return value.Value
			case *ast.IntValue:
				return value.Value
			case *ast.FloatValue:
				return value.Value
			case *ast.BooleanValue:
				return value.Value
			default:
				return nil
			}
		},
	})
}

type rowResult struct {
	Columns                 []db.ColumnMetadata
	Rows                    []row
	Returned, Limit, Offset int
	HasMore                 bool
}
type row struct{ Fields []rowField }
type rowField struct {
	Name, DataType string
	IsNull         bool
	Value          interface{}
}
