package introspect

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/semay-cli/db-introspect/internal/db"
)

type Snapshot struct {
	GeneratedAt time.Time
	Schemas     []db.SchemaMetadata
}

type Service struct {
	database *db.Database
	ttl      time.Duration
	mu       sync.RWMutex
	snapshot *Snapshot
	refresh  sync.Mutex
}

func NewService(database *db.Database, ttl time.Duration) *Service {
	return &Service{database: database, ttl: ttl}
}

// Schema discovers only one named schema. It avoids the full-catalog scan
// performed by Snapshot and is used by the filtered GraphQL query.
func (s *Service) Schema(ctx context.Context, name string, forceRefresh bool) (*db.SchemaMetadata, error) {
	if strings.TrimSpace(name) == "" {
		return nil, fmt.Errorf("schema name is required")
	}
	if !forceRefresh {
		s.mu.RLock()
		current := s.snapshot
		s.mu.RUnlock()
		if current != nil && (s.ttl <= 0 || time.Since(current.GeneratedAt) < s.ttl) {
			return current.FindSchema(name)
		}
	}

	var result db.SchemaMetadata
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		if err := s.ensureSchema(ctx, tx, name); err != nil {
			return err
		}
		result = db.SchemaMetadata{Name: name}
		tables, err := s.database.Dialect.DiscoverTables(ctx, tx, name)
		if err != nil {
			return fmt.Errorf("discover tables in schema %q: %w", name, err)
		}
		for i := range tables {
			if err := s.enrichTable(ctx, tx, &tables[i]); err != nil {
				return err
			}
		}
		result.Tables = tables
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// Table discovers only one named table and its columns/foreign keys. It is
// used by table metadata and row queries so they do not scan every database
// schema first.
func (s *Service) Table(ctx context.Context, schemaName, tableName string, forceRefresh bool) (*db.TableMetadata, error) {
	if strings.TrimSpace(schemaName) == "" || strings.TrimSpace(tableName) == "" {
		return nil, fmt.Errorf("schema and table names are required")
	}
	if !forceRefresh {
		s.mu.RLock()
		current := s.snapshot
		s.mu.RUnlock()
		if current != nil && (s.ttl <= 0 || time.Since(current.GeneratedAt) < s.ttl) {
			return current.FindTable(schemaName, tableName)
		}
	}

	var result db.TableMetadata
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		if err := s.ensureSchema(ctx, tx, schemaName); err != nil {
			return err
		}
		tables, err := s.database.Dialect.DiscoverTables(ctx, tx, schemaName)
		if err != nil {
			return fmt.Errorf("discover tables in schema %q: %w", schemaName, err)
		}
		for i := range tables {
			if tables[i].Name == tableName {
				if err := s.enrichTable(ctx, tx, &tables[i]); err != nil {
					return err
				}
				result = tables[i]
				return nil
			}
		}
		return fmt.Errorf("table %q.%q was not found", schemaName, tableName)
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func (s *Service) ensureSchema(ctx context.Context, tx *sql.Tx, name string) error {
	names, err := s.database.Dialect.DiscoverSchemas(ctx, tx)
	if err != nil {
		return fmt.Errorf("discover schemas: %w", err)
	}
	for _, candidate := range names {
		if candidate == name {
			return nil
		}
	}
	return fmt.Errorf("schema %q was not found", name)
}

func (s *Service) enrichTable(ctx context.Context, tx *sql.Tx, table *db.TableMetadata) error {
	columns, err := s.database.Dialect.DiscoverColumns(ctx, tx, table.Schema, table.Name)
	if err != nil {
		return fmt.Errorf("discover columns for %s.%s: %w", table.Schema, table.Name, err)
	}
	foreignKeys, err := s.database.Dialect.DiscoverForeignKeys(ctx, tx, table.Schema, table.Name)
	if err != nil {
		return fmt.Errorf("discover foreign keys for %s.%s: %w", table.Schema, table.Name, err)
	}
	table.Columns = columns
	table.ForeignKeys = foreignKeys
	return nil
}

func (s *Service) Snapshot(ctx context.Context, forceRefresh bool) (*Snapshot, error) {
	s.mu.RLock()
	current := s.snapshot
	s.mu.RUnlock()
	if !forceRefresh && current != nil && (s.ttl <= 0 || time.Since(current.GeneratedAt) < s.ttl) {
		return current, nil
	}

	s.refresh.Lock()
	defer s.refresh.Unlock()
	s.mu.RLock()
	current = s.snapshot
	s.mu.RUnlock()
	if !forceRefresh && current != nil && (s.ttl <= 0 || time.Since(current.GeneratedAt) < s.ttl) {
		return current, nil
	}

	var schemas []db.SchemaMetadata
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		names, err := s.database.Dialect.DiscoverSchemas(ctx, tx)
		if err != nil {
			return fmt.Errorf("discover schemas: %w", err)
		}
		for _, schemaName := range names {
			schema := db.SchemaMetadata{Name: schemaName}
			tables, err := s.database.Dialect.DiscoverTables(ctx, tx, schemaName)
			if err != nil {
				return fmt.Errorf("discover tables in schema %q: %w", schemaName, err)
			}
			for i := range tables {
				table := &tables[i]
				table.Columns, err = s.database.Dialect.DiscoverColumns(ctx, tx, schemaName, table.Name)
				if err != nil {
					return fmt.Errorf("discover columns for %s.%s: %w", schemaName, table.Name, err)
				}
				table.ForeignKeys, err = s.database.Dialect.DiscoverForeignKeys(ctx, tx, schemaName, table.Name)
				if err != nil {
					return fmt.Errorf("discover foreign keys for %s.%s: %w", schemaName, table.Name, err)
				}
			}
			schema.Tables = tables
			schemas = append(schemas, schema)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	result := &Snapshot{GeneratedAt: time.Now().UTC(), Schemas: schemas}
	s.mu.Lock()
	s.snapshot = result
	s.mu.Unlock()
	return result, nil
}

func (s *Snapshot) FindSchema(name string) (*db.SchemaMetadata, error) {
	for i := range s.Schemas {
		if s.Schemas[i].Name == name {
			return &s.Schemas[i], nil
		}
	}
	return nil, fmt.Errorf("schema %q was not found", name)
}

func (s *Snapshot) FindTable(schemaName, tableName string) (*db.TableMetadata, error) {
	schema, err := s.FindSchema(schemaName)
	if err != nil {
		return nil, err
	}
	for i := range schema.Tables {
		if schema.Tables[i].Name == tableName {
			return &schema.Tables[i], nil
		}
	}
	return nil, fmt.Errorf("table %q.%q was not found", schemaName, tableName)
}

func FindColumn(t *db.TableMetadata, name string) (*db.ColumnMetadata, error) {
	for i := range t.Columns {
		if t.Columns[i].Name == name {
			return &t.Columns[i], nil
		}
	}
	return nil, fmt.Errorf("column %q was not found in %q.%q", name, t.Schema, t.Name)
}
