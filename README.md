# Read-only SQL GraphQL introspection service

This service uses Go, Fiber v3, and a dynamic GraphQL schema to inspect and query PostgreSQL, MySQL, or SQLite databases without domain-specific Go structs. It exposes only read operations.

## Run

Copy the sample configuration and replace `replace_me` with the database password:

```bash
cp .env.example .env
```

```bash
export DB_DRIVER=postgres
export DB_PASSWORD='set-this-from-your-secret-manager'
export DB_DSN="host=localhost user=bushu password=${DB_PASSWORD} dbname=blue_local port=5432 sslmode=disable"
go run ./cmd/server
```

## Use as a Go package

Another Go service can embed the same read-only GraphQL server:

```bash
go get github.com/semay-cli/db-introspect
```

```go
package main

import (
	"log"

	dbintrospect "github.com/semay-cli/db-introspect"
)

func main() {
	config, err := dbintrospect.LoadConfig() // loads .env and environment variables
	if err != nil {
		log.Fatal(err)
	}
	service, err := dbintrospect.New(config)
	if err != nil {
		log.Fatal(err)
	}
	defer service.Close()
	log.Fatal(service.Listen())
}
```

For a host application that already owns a configured `*sql.DB` pool, use `NewWithSQLDB(config, pool)`. The pool remains caller-owned; this package still applies read-only transaction and SQL safeguards.

An embedding application can provide its own `*slog.Logger` through `config.Logger`; when it is omitted, the package creates a structured logger that writes to stdout.

The service automatically loads a `.env` file from its working directory for local development. Already-exported environment variables take precedence. Useful configuration includes `HTTP_ADDR` (default `:8080`), `APP_ENV` (default `development`), `LOG_LEVEL` (default `info`), `LOG_FORMAT` (`text` or `json`, default `text`), `DB_QUERY_TIMEOUT` (default `10s`), `INTROSPECTION_TTL` (default `60s`), `MAX_PAGE_SIZE` (default `1000`), and `ENABLE_GRAPHIQL` (default `true`). Logs are written to stdout and include startup, HTTP request, GraphQL, authentication, and health-check diagnostics. Request bodies and Authorization headers—including bearer tokens—are not logged, and DSNs are not emitted as log fields. GraphiQL is only registered outside production at `/graphiql`. Health is available at `/health`.

## Keycloak / OAuth2 bearer-token protection

Set the Keycloak certificate URL, exact token issuer, and client ID in `.env`. Supplying `KEYCLOAK_CERTIFICATE_URL` automatically enables authentication unless `KEYCLOAK_ENABLED=false` is set explicitly:

```env
KEYCLOAK_ENABLED=true
KEYCLOAK_CERTIFICATE_URL=https://keycloak.example.com/realms/realmName/protocol/openid-connect/certs
KEYCLOAK_ISSUER=https://keycloak.example.com/realms/realmName
KEYCLOAK_CLIENT_ID=realm_client_id
# Optional: require a realm or client role on every request.
# KEYCLOAK_REQUIRED_ROLE=platform-user
```

`KEYCLOAK_ISSUER` must exactly match the token's `iss` claim. This is important when one Keycloak URL contains `/auth` and another does not. The token endpoint and admin users endpoint may be configured as `KEYCLOAK_TOKEN_ENDPOINT`, `KEYCLOAK_HOST`, and `KEYCLOAK_USERS_ENDPOINT` for application-level use, but this read-only resource server does not call them to validate tokens. It validates the signature locally using the JWKS certificate URL, checks expiry, issuer, and the configured client via `aud` or `azp`.

The supplied `http://` Keycloak URL requires an explicit opt-in because JWKS retrieval over HTTP can be intercepted:

```env
KEYCLOAK_ALLOW_INSECURE_HTTP=true
```

Use HTTPS in production. `/health` remains public for liveness/readiness probes; `/graphql` and `/graphiql` require `Authorization: Bearer <access-token>` when Keycloak protection is enabled. The Keycloak configuration also accepts the dotted names from Spring-style configuration, such as `keycloak.certificate.url` and `keycloak.client.id`.

## GraphQL examples

List schemas and their tables:

```graphql
query {
  schemas {
    name
    tables { name kind }
  }
}
```

Inspect only one schema to avoid scanning the full database catalog:

```graphql
query {
  schemas(schema: "public") {
    name
    tables { name kind }
  }
}
```

Inspect a table, including column metadata and foreign keys:

```graphql
query {
  table(schema: "public", name: "users") {
    schema
    name
    columns { name dataType nullable primaryKey ordinal }
    foreignKeys { columnName referencedSchema referencedTable referencedColumn }
  }
}
```

Query arbitrary rows. `value` is a JSON-compatible scalar; `isNull` distinguishes SQL `NULL` from an empty string or zero:

```graphql
query {
  rows(
    schema: "public"
    table: "users"
    columns: ["id", "email", "created_at"]
    filters: [{column: "email", operator: LIKE, value: "%@example.com"}]
    orderBy: [{column: "created_at", direction: DESC}]
    limit: 25
    offset: 0
  ) {
    columns { name dataType nullable }
    rows { fields { name dataType isNull value } }
    returned hasMore
  }
}
```

`/graphql` accepts a normal GraphQL JSON POST body such as `{"query":"{ schemas { name } }"}`. There is intentionally no mutation root and no raw-SQL field. Identifiers are checked against the cached live catalog, values are parameterized, and every generated statement is checked by the read-only SQL guard.

## curl and Postman examples

The examples below use port `9500`. Change it if `HTTP_ADDR` is configured differently. Set `TOKEN` when Keycloak protection is enabled; otherwise remove the `Authorization` header.

List schemas and tables:

```bash
curl -X POST http://localhost:9500/graphql \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer $TOKEN" \
  --data-raw '{"query":"query { schemas { name tables { name kind } } }"}'
```

Refresh the cached schema metadata:

```bash
curl -X POST http://localhost:9500/graphql \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer $TOKEN" \
  --data-raw '{"query":"query { schemas(refresh: true) { name tables { name kind } } }"}'
```

List one schema with curl:

```bash
curl -X POST http://localhost:9500/graphql \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer $TOKEN" \
  --data-raw '{"query":"query { schemas(schema: \"public\") { name tables { name kind } } }"}'
```

Inspect table columns and foreign keys:

```bash
curl -X POST http://localhost:9500/graphql \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer $TOKEN" \
  --data-raw '{"query":"query { table(schema: \"public\", name: \"users\") { schema name kind columns { name dataType nullable primaryKey ordinal } foreignKeys { columnName referencedSchema referencedTable referencedColumn } } }"}'
```

Query filtered, sorted, paginated rows:

```bash
curl -X POST http://localhost:9500/graphql \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer $TOKEN" \
  --data-raw '{"query":"query { rows(schema: \"public\", table: \"users\", columns: [\"id\", \"email\", \"created_at\"], filters: [{column: \"email\", operator: LIKE, value: \"%@example.com\"}], orderBy: [{column: \"created_at\", direction: DESC}], limit: 20, offset: 0) { columns { name dataType nullable } rows { fields { name dataType isNull value } } returned limit offset hasMore } }"}'
```

### Postman

Create a `POST` request to `http://localhost:9500/graphql` with:

- Header: `Content-Type: application/json`
- Header when enabled: `Authorization: Bearer <ACCESS_TOKEN>`
- Body: `raw` → `JSON`

```json
{
  "query": "query { schemas { name tables { name kind } } }"
}
```

## Read-only defense in depth

Every operation runs through a dedicated `database/sql` connection and `sql.TxOptions{ReadOnly:true}` transaction. PostgreSQL sets both session and transaction read-only flags, MySQL sets the session transaction mode, and SQLite enables `PRAGMA query_only`. The generated SQL uses quoted, catalog-validated identifiers and parameters. The SQL guard rejects non-read statement classes and multi-statement input. For strongest isolation, use a database role that has only `CONNECT`, `USAGE`, and `SELECT` privileges.

## Project layout

- `cmd/server`: process entry point
- `internal/config`: environment configuration
- `internal/db`: pooled connections, dialects, catalog metadata, read-only enforcement
- `internal/introspect`: runtime metadata discovery and TTL cache
- `internal/graphql`: dynamic GraphQL contract and safe SQL builder
- `internal/http`: Fiber routes and GraphiQL

## Testing

Run the local integration suite:

```bash
go test -count=1 ./...
```

The HTTP tests use a temporary SQLite database and cover `/health`, `/graphql`, `/graphiql`, and production GraphiQL disabling. To run the live PostgreSQL HTTP end-to-end test with the supplied connection, provide the DSN through the environment:

```bash
TEST_POSTGRES_DSN="host=localhost user=bushu password=${DB_PASSWORD} dbname=blue_local port=5432 sslmode=disable" \
  go test -count=1 ./internal/http -run TestPostgresHTTPEndToEnd -v
```

The PostgreSQL test skips when the database is unreachable and passes once the configured connection is available.
