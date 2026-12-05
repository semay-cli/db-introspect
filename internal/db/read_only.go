package db

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
	"unicode"
)

// Database owns a pooled database/sql handle and exposes only read-only
// transactions to the rest of the application.
type Database struct {
	sqlDB   *sql.DB
	Dialect Dialect
}

// NewFromSQL wraps an already-configured database/sql pool. The caller owns
// the pool and remains responsible for closing it.
func NewFromSQL(sqlDB *sql.DB, driver string) (*Database, error) {
	if sqlDB == nil {
		return nil, fmt.Errorf("database pool is nil")
	}
	dialect, err := NewDialect(driver)
	if err != nil {
		return nil, err
	}
	return &Database{sqlDB: sqlDB, Dialect: dialect}, nil
}

func New(driver, dsn string, maxOpen, maxIdle int, lifetime, idleTime time.Duration) (*Database, error) {
	dialect, err := NewDialect(driver)
	if err != nil {
		return nil, err
	}
	sqlDB, err := sql.Open(driverName(driver), dsn)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	sqlDB.SetMaxOpenConns(maxOpen)
	sqlDB.SetMaxIdleConns(maxIdle)
	sqlDB.SetConnMaxLifetime(lifetime)
	sqlDB.SetConnMaxIdleTime(idleTime)
	return &Database{sqlDB: sqlDB, Dialect: dialect}, nil
}

func (d *Database) Ping(ctx context.Context) error {
	if err := d.sqlDB.PingContext(ctx); err != nil {
		return fmt.Errorf("ping database: %w", err)
	}
	return nil
}

func (d *Database) Close() error { return d.sqlDB.Close() }

// Read runs fn on a transaction that is read-only at both database/sql and
// dialect/session levels. No caller receives an unrestricted *sql.DB handle.
func (d *Database) Read(ctx context.Context, fn func(*sql.Tx) error) error {
	conn, err := d.sqlDB.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire database connection: %w", err)
	}
	defer conn.Close()

	if err := d.Dialect.SetSessionReadOnly(ctx, conn); err != nil {
		return fmt.Errorf("configure read-only session: %w", err)
	}
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return fmt.Errorf("begin read-only transaction: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	if err := d.Dialect.SetTransactionReadOnly(ctx, tx); err != nil {
		return fmt.Errorf("configure read-only transaction: %w", err)
	}
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit read-only transaction: %w", err)
	}
	committed = true
	return nil
}

func driverName(driver string) string {
	switch strings.ToLower(strings.TrimSpace(driver)) {
	case "postgres", "postgresql":
		return "pgx"
	case "sqlite", "sqlite3":
		return "sqlite3"
	default:
		return driver
	}
}

// ValidateReadOnlyStatement is a final defense for any SQL executed by this
// service. User SQL is never accepted by GraphQL, but generated SQL still
// passes through this guard before execution.
func ValidateReadOnlyStatement(statement string) error {
	keyword, semicolon := firstSQLKeyword(statement)
	if semicolon {
		return fmt.Errorf("multiple SQL statements are not allowed")
	}
	switch keyword {
	case "SELECT", "SHOW", "DESCRIBE", "DESC", "EXPLAIN", "PRAGMA":
		return nil
	case "":
		return fmt.Errorf("empty SQL statement")
	default:
		return fmt.Errorf("read-only policy rejected SQL statement starting with %q", keyword)
	}
}

func firstSQLKeyword(statement string) (string, bool) {
	var token strings.Builder
	keyword := ""
	inSingle, inDouble, inBacktick, inLineComment, inBlockComment := false, false, false, false, false
	for i := 0; i < len(statement); i++ {
		c := statement[i]
		if inLineComment {
			if c == '\n' {
				inLineComment = false
			}
			continue
		}
		if inBlockComment {
			if c == '*' && i+1 < len(statement) && statement[i+1] == '/' {
				inBlockComment = false
				i++
			}
			continue
		}
		if inSingle {
			if c == '\'' {
				if i+1 < len(statement) && statement[i+1] == '\'' {
					i++
				} else {
					inSingle = false
				}
			}
			continue
		}
		if inDouble {
			if c == '"' {
				inDouble = false
			}
			continue
		}
		if inBacktick {
			if c == '`' {
				inBacktick = false
			}
			continue
		}
		switch c {
		case '\'', '"', '`':
			inSingle, inDouble, inBacktick = c == '\'', c == '"', c == '`'
		case '-':
			if i+1 < len(statement) && statement[i+1] == '-' {
				inLineComment = true
				i++
			}
		case '/':
			if i+1 < len(statement) && statement[i+1] == '*' {
				inBlockComment = true
				i++
			}
		case ';':
			if keyword == "" {
				keyword = strings.ToUpper(token.String())
			}
			return keyword, true
		default:
			if unicode.IsLetter(rune(c)) {
				if keyword == "" {
					token.WriteByte(c)
				}
			} else if token.Len() > 0 {
				if keyword == "" {
					keyword = strings.ToUpper(token.String())
				}
				token.Reset()
			} else if !unicode.IsSpace(rune(c)) {
				if keyword == "" {
					return "", false
				}
			}
		}
	}
	if keyword == "" {
		keyword = strings.ToUpper(token.String())
	}
	return keyword, false
}
