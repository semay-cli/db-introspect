package db

import (
	"context"
	"database/sql"
)

// Metadata is intentionally driver-neutral. Dialects map their catalog
// representations into these structures.
type SchemaMetadata struct {
	Name   string
	Tables []TableMetadata
}

type TableMetadata struct {
	Schema      string
	Name        string
	Kind        string
	Columns     []ColumnMetadata
	ForeignKeys []ForeignKeyMetadata
}

type ColumnMetadata struct {
	Name       string
	DataType   string
	Nullable   bool
	PrimaryKey bool
	Ordinal    int
}

type ForeignKeyMetadata struct {
	ColumnName       string
	ReferencedSchema string
	ReferencedTable  string
	ReferencedColumn string
}

// Dialect contains both safety hooks and catalog discovery operations. A new
// SQL driver only needs to implement this interface and register its driver.
type Dialect interface {
	Name() string
	QuoteIdentifier(identifier string) string
	Placeholder(position int) string
	SetSessionReadOnly(context.Context, *Conn) error
	SetTransactionReadOnly(context.Context, *Tx) error
	DiscoverSchemas(context.Context, *Tx) ([]string, error)
	DiscoverTables(context.Context, *Tx, string) ([]TableMetadata, error)
	DiscoverColumns(context.Context, *Tx, string, string) ([]ColumnMetadata, error)
	DiscoverForeignKeys(context.Context, *Tx, string, string) ([]ForeignKeyMetadata, error)
}

// Conn and Tx keep the public dialect contract small while allowing the db
// package to control the actual database/sql lifecycle.
type Conn = sql.Conn
type Tx = sql.Tx
