package introspect

import (
	"context"
	"database/sql"
	"fmt"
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
