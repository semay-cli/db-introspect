package httpserver

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/semay-cli/db-introspect/internal/db"
	graphqlapi "github.com/semay-cli/db-introspect/internal/graphql"
	"github.com/semay-cli/db-introspect/internal/introspect"
)

func TestHTTPIntegrationRoutes(t *testing.T) {
	server, cleanup := newSQLiteHTTPServer(t, "development")
	defer cleanup()

	t.Run("health", func(t *testing.T) {
		response := request(t, server.App(), http.MethodGet, "/health", "", "")
		if response.status != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", response.status, response.body)
		}
		var payload map[string]string
		decodeJSON(t, response.body, &payload)
		if payload["status"] != "ok" {
			t.Fatalf("unexpected health response: %#v", payload)
		}
	})

	t.Run("graphql", func(t *testing.T) {
		body := `{"query":"{ schemas(schema: \"main\") { name tables { name kind } } }"}`
		response := request(t, server.App(), http.MethodPost, "/graphql", body, "application/json")
		if response.status != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", response.status, response.body)
		}
		var payload struct {
			Data   map[string]interface{} `json:"data"`
			Errors []interface{}          `json:"errors"`
		}
		decodeJSON(t, response.body, &payload)
		if len(payload.Errors) != 0 {
			t.Fatalf("unexpected GraphQL errors: %#v", payload.Errors)
		}
		if _, ok := payload.Data["schemas"]; !ok {
			t.Fatalf("schemas field missing from response: %#v", payload.Data)
		}
	})

	t.Run("graphiql", func(t *testing.T) {
		response := request(t, server.App(), http.MethodGet, "/graphiql", "", "")
		if response.status != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", response.status, response.body)
		}
		if !strings.HasPrefix(response.contentType, "text/html") {
			t.Fatalf("expected HTML content type, got %q", response.contentType)
		}
		if !strings.Contains(response.body, "GraphiQL.createFetcher") {
			t.Fatalf("GraphiQL page did not contain the client bootstrap")
		}
	})
}

func TestGraphiQLIsDisabledInProduction(t *testing.T) {
	server, cleanup := newSQLiteHTTPServer(t, "production")
	defer cleanup()
	response := request(t, server.App(), http.MethodGet, "/graphiql", "", "")
	if response.status != http.StatusNotFound {
		t.Fatalf("expected production GraphiQL route to be disabled, got %d", response.status)
	}
}

// TestPostgresHTTPEndToEnd is opt-in because it talks to an external database.
// Run it with the supplied connection, for example:
//
//	TEST_POSTGRES_DSN='host=localhost user=bushu password=... dbname=blue_local port=5432 sslmode=disable' \
//	  go test ./internal/http -run TestPostgresHTTPEndToEnd -v
//
// It skips while PostgreSQL is offline and exercises /health and /graphql as
// soon as the configured database becomes reachable.
func TestPostgresHTTPEndToEnd(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		dsn = os.Getenv("DB_DSN")
	}
	if dsn == "" {
		t.Skip("set TEST_POSTGRES_DSN or DB_DSN to run the PostgreSQL end-to-end test")
	}

	database, err := db.New("postgres", dsn, 4, 2, time.Minute, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	pingContext, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	err = database.Ping(pingContext)
	cancel()
	if err != nil {
		t.Skipf("PostgreSQL is not available: %v", err)
	}

	metadata := introspect.NewService(database, time.Minute)
	api, err := graphqlapi.New(database, metadata, 100)
	if err != nil {
		t.Fatal(err)
	}
	server := New(database, api, Config{
		Environment: "production", QueryTimeout: 10 * time.Second,
		BodyLimit: 1 << 20, EnableGraphiQL: false,
	})

	health := request(t, server.App(), http.MethodGet, "/health", "", "")
	if health.status != http.StatusOK {
		t.Fatalf("PostgreSQL /health returned %d: %s", health.status, health.body)
	}
	graphqlResponse := request(t, server.App(), http.MethodPost, "/graphql", `{"query":"{ schemas { name tables { name } } }"}`, "application/json")
	if graphqlResponse.status != http.StatusOK {
		t.Fatalf("PostgreSQL /graphql returned %d: %s", graphqlResponse.status, graphqlResponse.body)
	}
	var payload struct {
		Errors []interface{} `json:"errors"`
	}
	decodeJSON(t, graphqlResponse.body, &payload)
	if len(payload.Errors) != 0 {
		t.Fatalf("PostgreSQL GraphQL errors: %#v", payload.Errors)
	}
}

type httpResponse struct {
	status      int
	body        string
	contentType string
}

func request(t *testing.T, app *fiber.App, method, path, body, contentType string) httpResponse {
	t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	response, err := app.Test(request, fiber.TestConfig{Timeout: 10 * time.Second, FailOnTimeout: true})
	if err != nil {
		t.Fatalf("request %s %s: %v", method, path, err)
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return httpResponse{status: response.StatusCode, body: string(responseBody), contentType: response.Header.Get("Content-Type")}
}

func decodeJSON(t *testing.T, body string, target interface{}) {
	t.Helper()
	if err := json.Unmarshal([]byte(body), target); err != nil {
		t.Fatalf("invalid JSON response %q: %v", body, err)
	}
}

func newSQLiteHTTPServer(t *testing.T, environment string) (*Server, func()) {
	t.Helper()
	databasePath := filepath.Join(t.TempDir(), "http-test.db")
	setup, err := sql.Open("sqlite3", databasePath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = setup.Exec(`CREATE TABLE users (id INTEGER PRIMARY KEY, email TEXT NOT NULL); INSERT INTO users (email) VALUES ('a@example.com');`)
	if err != nil {
		setup.Close()
		t.Fatal(err)
	}
	if err := setup.Close(); err != nil {
		t.Fatal(err)
	}

	database, err := db.New("sqlite3", databasePath, 1, 1, time.Minute, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	metadata := introspect.NewService(database, time.Minute)
	api, err := graphqlapi.New(database, metadata, 100)
	if err != nil {
		database.Close()
		t.Fatal(err)
	}
	server := New(database, api, Config{
		Environment: environment, QueryTimeout: 5 * time.Second,
		BodyLimit: 1 << 20, EnableGraphiQL: true,
	})
	return server, func() { _ = database.Close() }
}
