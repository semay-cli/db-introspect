package db

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

func NewDialect(driver string) (Dialect, error) {
	switch strings.ToLower(strings.TrimSpace(driver)) {
	case "postgres", "postgresql", "pgx":
		return postgresDialect{}, nil
	case "mysql":
		return mysqlDialect{}, nil
	case "sqlite", "sqlite3":
		return sqliteDialect{}, nil
	default:
		return nil, fmt.Errorf("unsupported database driver %q; supported drivers: postgres, mysql, sqlite3", driver)
	}
}

type postgresDialect struct{}

func (postgresDialect) Name() string { return "postgres" }
func (postgresDialect) QuoteIdentifier(identifier string) string {
	return `"` + strings.ReplaceAll(identifier, `"`, `""`) + `"`
}
func (postgresDialect) Placeholder(position int) string { return fmt.Sprintf("$%d", position) }
func (postgresDialect) SetSessionReadOnly(ctx context.Context, conn *sql.Conn) error {
	_, err := conn.ExecContext(ctx, "SET default_transaction_read_only = on")
	return err
}
func (postgresDialect) SetTransactionReadOnly(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, "SET TRANSACTION READ ONLY")
	return err
}
func (postgresDialect) DiscoverSchemas(ctx context.Context, tx *sql.Tx) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT schema_name
		FROM information_schema.schemata
		WHERE schema_name NOT IN ('information_schema', 'pg_catalog')
		  AND schema_name NOT LIKE 'pg_toast%'
		ORDER BY schema_name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		result = append(result, name)
	}
	return result, rows.Err()
}
func (postgresDialect) DiscoverTables(ctx context.Context, tx *sql.Tx, schema string) ([]TableMetadata, error) {
	rows, err := tx.QueryContext(ctx, `SELECT table_name, table_type
		FROM information_schema.tables
		WHERE table_schema = $1 AND table_type IN ('BASE TABLE', 'VIEW', 'FOREIGN')
		ORDER BY table_name`, schema)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []TableMetadata
	for rows.Next() {
		var table TableMetadata
		if err := rows.Scan(&table.Name, &table.Kind); err != nil {
			return nil, err
		}
		table.Schema = schema
		result = append(result, table)
	}
	return result, rows.Err()
}
func (postgresDialect) DiscoverColumns(ctx context.Context, tx *sql.Tx, schema, table string) ([]ColumnMetadata, error) {
	rows, err := tx.QueryContext(ctx, `SELECT c.column_name, c.data_type, c.is_nullable,
		CASE WHEN EXISTS (
			SELECT 1 FROM information_schema.table_constraints tc
			JOIN information_schema.key_column_usage kcu ON kcu.constraint_name = tc.constraint_name
				AND kcu.table_schema = tc.table_schema AND kcu.table_name = tc.table_name
			WHERE tc.constraint_type = 'PRIMARY KEY' AND tc.table_schema = c.table_schema
				AND tc.table_name = c.table_name AND kcu.column_name = c.column_name
		) THEN true ELSE false END, c.ordinal_position
		FROM information_schema.columns c
		WHERE c.table_schema = $1 AND c.table_name = $2
		ORDER BY c.ordinal_position`, schema, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []ColumnMetadata
	for rows.Next() {
		var column ColumnMetadata
		var nullable string
		if err := rows.Scan(&column.Name, &column.DataType, &nullable, &column.PrimaryKey, &column.Ordinal); err != nil {
			return nil, err
		}
		column.Nullable = nullable == "YES"
		result = append(result, column)
	}
	return result, rows.Err()
}
func (postgresDialect) DiscoverForeignKeys(ctx context.Context, tx *sql.Tx, schema, table string) ([]ForeignKeyMetadata, error) {
	rows, err := tx.QueryContext(ctx, `SELECT kcu.column_name, ccu.table_schema, ccu.table_name, ccu.column_name
		FROM information_schema.table_constraints tc
		JOIN information_schema.key_column_usage kcu ON kcu.constraint_name = tc.constraint_name
			AND kcu.table_schema = tc.table_schema AND kcu.table_name = tc.table_name
		JOIN information_schema.constraint_column_usage ccu ON ccu.constraint_name = tc.constraint_name
			AND ccu.constraint_schema = tc.constraint_schema
		WHERE tc.constraint_type = 'FOREIGN KEY' AND tc.table_schema = $1 AND tc.table_name = $2
		ORDER BY kcu.ordinal_position`, schema, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []ForeignKeyMetadata
	for rows.Next() {
		var fk ForeignKeyMetadata
		if err := rows.Scan(&fk.ColumnName, &fk.ReferencedSchema, &fk.ReferencedTable, &fk.ReferencedColumn); err != nil {
			return nil, err
		}
		result = append(result, fk)
	}
	return result, rows.Err()
}

type mysqlDialect struct{}

func (mysqlDialect) Name() string { return "mysql" }
func (mysqlDialect) QuoteIdentifier(identifier string) string {
	return "`" + strings.ReplaceAll(identifier, "`", "``") + "`"
}
func (mysqlDialect) Placeholder(int) string { return "?" }
func (mysqlDialect) SetSessionReadOnly(ctx context.Context, conn *sql.Conn) error {
	_, err := conn.ExecContext(ctx, "SET SESSION TRANSACTION READ ONLY")
	return err
}
func (mysqlDialect) SetTransactionReadOnly(context.Context, *sql.Tx) error { return nil }
func (mysqlDialect) DiscoverSchemas(ctx context.Context, tx *sql.Tx) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT schema_name FROM information_schema.schemata
		WHERE schema_name NOT IN ('information_schema', 'mysql', 'performance_schema', 'sys')
		ORDER BY schema_name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		result = append(result, name)
	}
	return result, rows.Err()
}
func (mysqlDialect) DiscoverTables(ctx context.Context, tx *sql.Tx, schema string) ([]TableMetadata, error) {
	rows, err := tx.QueryContext(ctx, `SELECT table_name, table_type FROM information_schema.tables
		WHERE table_schema = ? AND table_type IN ('BASE TABLE', 'VIEW') ORDER BY table_name`, schema)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []TableMetadata
	for rows.Next() {
		var table TableMetadata
		if err := rows.Scan(&table.Name, &table.Kind); err != nil {
			return nil, err
		}
		table.Schema = schema
		result = append(result, table)
	}
	return result, rows.Err()
}
func (mysqlDialect) DiscoverColumns(ctx context.Context, tx *sql.Tx, schema, table string) ([]ColumnMetadata, error) {
	rows, err := tx.QueryContext(ctx, `SELECT column_name, column_type, is_nullable, column_key, ordinal_position
		FROM information_schema.columns WHERE table_schema = ? AND table_name = ? ORDER BY ordinal_position`, schema, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []ColumnMetadata
	for rows.Next() {
		var column ColumnMetadata
		var nullable, key string
		if err := rows.Scan(&column.Name, &column.DataType, &nullable, &key, &column.Ordinal); err != nil {
			return nil, err
		}
		column.Nullable = nullable == "YES"
		column.PrimaryKey = key == "PRI"
		result = append(result, column)
	}
	return result, rows.Err()
}
func (mysqlDialect) DiscoverForeignKeys(ctx context.Context, tx *sql.Tx, schema, table string) ([]ForeignKeyMetadata, error) {
	rows, err := tx.QueryContext(ctx, `SELECT column_name, referenced_table_schema, referenced_table_name, referenced_column_name
		FROM information_schema.key_column_usage WHERE table_schema = ? AND table_name = ?
		AND referenced_table_name IS NOT NULL ORDER BY ordinal_position`, schema, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []ForeignKeyMetadata
	for rows.Next() {
		var fk ForeignKeyMetadata
		if err := rows.Scan(&fk.ColumnName, &fk.ReferencedSchema, &fk.ReferencedTable, &fk.ReferencedColumn); err != nil {
			return nil, err
		}
		result = append(result, fk)
	}
	return result, rows.Err()
}

type sqliteDialect struct{}

func (sqliteDialect) Name() string { return "sqlite" }
func (sqliteDialect) QuoteIdentifier(identifier string) string {
	return `"` + strings.ReplaceAll(identifier, `"`, `""`) + `"`
}
func (sqliteDialect) Placeholder(int) string { return "?" }
func (sqliteDialect) SetSessionReadOnly(ctx context.Context, conn *sql.Conn) error {
	_, err := conn.ExecContext(ctx, "PRAGMA query_only = ON")
	return err
}
func (sqliteDialect) SetTransactionReadOnly(context.Context, *sql.Tx) error { return nil }
func (sqliteDialect) DiscoverSchemas(ctx context.Context, tx *sql.Tx) ([]string, error) {
	rows, err := tx.QueryContext(ctx, "PRAGMA database_list")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []string
	for rows.Next() {
		var seq int
		var name, file string
		if err := rows.Scan(&seq, &name, &file); err != nil {
			return nil, err
		}
		result = append(result, name)
	}
	return result, rows.Err()
}
func (s sqliteDialect) DiscoverTables(ctx context.Context, tx *sql.Tx, schema string) ([]TableMetadata, error) {
	catalog := s.QuoteIdentifier(schema) + ".sqlite_master"
	if schema == "temp" {
		catalog = "sqlite_temp_master"
	}
	query := fmt.Sprintf(`SELECT name, CASE type WHEN 'view' THEN 'VIEW' ELSE 'TABLE' END FROM %s WHERE type IN ('table', 'view') AND name NOT LIKE 'sqlite_%%' ORDER BY name`, catalog)
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []TableMetadata
	for rows.Next() {
		var table TableMetadata
		if err := rows.Scan(&table.Name, &table.Kind); err != nil {
			return nil, err
		}
		table.Schema = schema
		result = append(result, table)
	}
	return result, rows.Err()
}
func (s sqliteDialect) DiscoverColumns(ctx context.Context, tx *sql.Tx, schema, table string) ([]ColumnMetadata, error) {
	query := fmt.Sprintf("PRAGMA %s.table_info('%s')", s.QuoteIdentifier(schema), strings.ReplaceAll(table, "'", "''"))
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []ColumnMetadata
	for rows.Next() {
		var cid, notNull, pk int
		var name, dataType, defaultValue any
		if err := rows.Scan(&cid, &name, &dataType, &notNull, &defaultValue, &pk); err != nil {
			return nil, err
		}
		result = append(result, ColumnMetadata{Name: fmt.Sprint(name), DataType: fmt.Sprint(dataType), Nullable: notNull == 0, PrimaryKey: pk > 0, Ordinal: cid + 1})
	}
	return result, rows.Err()
}
func (s sqliteDialect) DiscoverForeignKeys(ctx context.Context, tx *sql.Tx, schema, table string) ([]ForeignKeyMetadata, error) {
	query := fmt.Sprintf("PRAGMA %s.foreign_key_list('%s')", s.QuoteIdentifier(schema), strings.ReplaceAll(table, "'", "''"))
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []ForeignKeyMetadata
	for rows.Next() {
		var id, seq int
		var refTable, from, to, onUpdate, onDelete, match string
		if err := rows.Scan(&id, &seq, &refTable, &from, &to, &onUpdate, &onDelete, &match); err != nil {
			return nil, err
		}
		result = append(result, ForeignKeyMetadata{ColumnName: from, ReferencedSchema: schema, ReferencedTable: refTable, ReferencedColumn: to})
	}
	return result, rows.Err()
}
