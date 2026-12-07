package config

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

// Config contains process configuration. DSNs should be supplied through a
// secret manager or environment, never committed to source control.
type Config struct {
	Logger                    *slog.Logger
	LogLevel                  string
	LogFormat                 string
	Address                   string
	Environment               string
	DBDriver                  string
	DBDSN                     string
	DBMaxOpenConns            int
	DBMaxIdleConns            int
	DBConnMaxLifetime         time.Duration
	DBConnMaxIdleTime         time.Duration
	QueryTimeout              time.Duration
	IntrospectionTTL          time.Duration
	MaxPageSize               int
	GraphQLBodyLimit          int
	EnableGraphiQL            bool
	KeycloakEnabled           bool
	KeycloakCertificateURL    string
	KeycloakIssuer            string
	KeycloakClientID          string
	KeycloakTokenEndpoint     string
	KeycloakHost              string
	KeycloakUsersEndpoint     string
	KeycloakRequiredRole      string
	KeycloakJWKSRefresh       time.Duration
	KeycloakAllowInsecureHTTP bool
}

func Load() (Config, error) {
	// .env is convenient for local development. godotenv.Load does not
	// override variables that are already exported by the process, so values
	// injected by Docker, Kubernetes, CI, or a secret manager take precedence.
	if err := godotenv.Load(); err != nil && !os.IsNotExist(err) {
		return Config{}, fmt.Errorf("load .env: %w", err)
	}

	keycloakCertificateURL := envAny("", "KEYCLOAK_CERTIFICATE_URL", "keycloak.certificate.url")
	keycloakEnabled := envBoolAny(false, "KEYCLOAK_ENABLED", "keycloak.enabled")
	if keycloakCertificateURL != "" && !hasEnv("KEYCLOAK_ENABLED", "keycloak.enabled") {
		keycloakEnabled = true
	}
	c := Config{
		LogLevel:                  env("LOG_LEVEL", "info"),
		LogFormat:                 env("LOG_FORMAT", "text"),
		Address:                   env("HTTP_ADDR", ":8080"),
		Environment:               strings.ToLower(env("APP_ENV", "development")),
		DBDriver:                  strings.ToLower(env("DB_DRIVER", "postgres")),
		DBDSN:                     os.Getenv("DB_DSN"),
		DBMaxOpenConns:            envInt("DB_MAX_OPEN_CONNS", 10),
		DBMaxIdleConns:            envInt("DB_MAX_IDLE_CONNS", 5),
		DBConnMaxLifetime:         envDuration("DB_CONN_MAX_LIFETIME", 30*time.Minute),
		DBConnMaxIdleTime:         envDuration("DB_CONN_MAX_IDLE_TIME", 5*time.Minute),
		QueryTimeout:              envDuration("DB_QUERY_TIMEOUT", 10*time.Second),
		IntrospectionTTL:          envDuration("INTROSPECTION_TTL", 60*time.Second),
		MaxPageSize:               envInt("MAX_PAGE_SIZE", 1000),
		GraphQLBodyLimit:          envInt("GRAPHQL_BODY_LIMIT", 1<<20),
		EnableGraphiQL:            envBool("ENABLE_GRAPHIQL", true),
		KeycloakEnabled:           keycloakEnabled,
		KeycloakCertificateURL:    keycloakCertificateURL,
		KeycloakIssuer:            envAny("", "KEYCLOAK_ISSUER", "keycloak.issuer"),
		KeycloakClientID:          envAny("", "KEYCLOAK_CLIENT_ID", "keycloak.client.id"),
		KeycloakTokenEndpoint:     envAny("", "KEYCLOAK_TOKEN_ENDPOINT", "keycloak.token.endpoint"),
		KeycloakHost:              envAny("", "KEYCLOAK_HOST", "keycloak.host"),
		KeycloakUsersEndpoint:     envAny("", "KEYCLOAK_USERS_ENDPOINT", "keycloak.users_endpoint"),
		KeycloakRequiredRole:      envAny("", "KEYCLOAK_REQUIRED_ROLE", "keycloak.required.role"),
		KeycloakJWKSRefresh:       envDurationAny(15*time.Minute, "KEYCLOAK_JWKS_REFRESH_INTERVAL", "keycloak.jwks.refresh.interval"),
		KeycloakAllowInsecureHTTP: envBoolAny(false, "KEYCLOAK_ALLOW_INSECURE_HTTP", "keycloak.allow.insecure.http"),
	}
	if c.DBDSN == "" {
		return Config{}, fmt.Errorf("DB_DSN is required")
	}
	if c.DBMaxOpenConns < 1 || c.DBMaxIdleConns < 0 || c.MaxPageSize < 1 || c.GraphQLBodyLimit < 1 {
		return Config{}, fmt.Errorf("database pool and query limits must be positive")
	}
	if c.DBMaxIdleConns > c.DBMaxOpenConns {
		c.DBMaxIdleConns = c.DBMaxOpenConns
	}
	if c.KeycloakEnabled && (c.KeycloakCertificateURL == "" || c.KeycloakIssuer == "" || c.KeycloakClientID == "") {
		return Config{}, fmt.Errorf("KEYCLOAK_CERTIFICATE_URL, KEYCLOAK_ISSUER, and KEYCLOAK_CLIENT_ID are required when Keycloak authentication is enabled")
	}
	return c, nil
}

func env(key, fallback string) string {
	return envAny(fallback, key)
}

func envAny(fallback string, keys ...string) string {
	for _, key := range keys {
		if value := strings.TrimSpace(os.Getenv(key)); value != "" {
			return value
		}
	}
	return fallback
}

func hasEnv(keys ...string) bool {
	for _, key := range keys {
		if strings.TrimSpace(os.Getenv(key)) != "" {
			return true
		}
	}
	return false
}

func envInt(key string, fallback int) int {
	value, err := strconv.Atoi(env(key, strconv.Itoa(fallback)))
	if err != nil {
		return fallback
	}
	return value
}

func envDuration(key string, fallback time.Duration) time.Duration {
	return envDurationAny(fallback, key)
}

func envDurationAny(fallback time.Duration, keys ...string) time.Duration {
	value, err := time.ParseDuration(envAny(fallback.String(), keys...))
	if err != nil {
		return fallback
	}
	return value
}

func envBool(key string, fallback bool) bool {
	return envBoolAny(fallback, key)
}

func envBoolAny(fallback bool, keys ...string) bool {
	value, err := strconv.ParseBool(envAny(strconv.FormatBool(fallback), keys...))
	if err != nil {
		return fallback
	}
	return value
}
