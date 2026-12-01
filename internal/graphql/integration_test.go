package graphqlapi

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/graphql-go/graphql"
	"github.com/semay-cli/db-introspect/internal/db"
	"github.com/semay-cli/db-introspect/internal/introspect"
)

func TestSQLiteDynamicReadOnlyQuery(t *testing.T) {
	databasePath := filepath.Join(t.TempDir(), "test.db")
	setup, err := sql.Open("sqlite3", databasePath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = setup.Exec(`CREATE TABLE users (id INTEGER PRIMARY KEY, email TEXT NOT NULL, nickname TEXT); INSERT INTO users (email, nickname) VALUES ('a@example.com', NULL), ('b@other.test', 'Bee');`)
	if err != nil {
		t.Fatal(err)
	}
	if err := setup.Close(); err != nil {
		t.Fatal(err)
	}

	database, err := db.New("sqlite3", databasePath, 1, 1, time.Minute, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	metadata := introspect.NewService(database, time.Hour)
	api, err := New(database, metadata, 100)
	if err != nil {
		t.Fatal(err)
	}
	result := graphql.Do(graphql.Params{Schema: api.Schema(), Context: context.Background(), RequestString: `query {
		rows(schema: "main", table: "users", filters: [{column: "email", operator: LIKE, value: "%@example.com"}], limit: 1) {
			columns { name nullable primaryKey }
			rows { fields { name isNull value } }
			returned hasMore
		}
	}`})
	if len(result.Errors) > 0 {
		t.Fatalf("GraphQL errors: %v", result.Errors)
	}
	data, ok := result.Data.(map[string]interface{})
	if !ok {
		t.Fatalf("unexpected response data: %#v", result.Data)
	}
	rows, ok := data["rows"].(map[string]interface{})
	if !ok {
		t.Fatalf("unexpected rows data: %#v", data["rows"])
	}
	if rows["returned"] != 1 || rows["hasMore"] != true {
		t.Fatalf("unexpected page info: %#v", rows)
	}

	// The connection has query_only enabled; writes through the service's
	// database handle are not exposed, and direct write attempts must fail.
	if err := database.Read(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.ExecContext(context.Background(), `INSERT INTO users (email) VALUES ('blocked@example.com')`)
		return err
	}); err == nil {
		t.Fatal("expected query_only to reject a write")
	}
}
