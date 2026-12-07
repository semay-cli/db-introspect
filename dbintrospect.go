// Package dbintrospect provides a read-only GraphQL service for dynamically
// discovering and querying connected SQL databases.
//
// The package can be embedded in another Go HTTP service or used to run the
// same Fiber server as cmd/server. It never exposes write operations through
// GraphQL.
package dbintrospect

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/semay-cli/db-introspect/internal/auth"
	internalconfig "github.com/semay-cli/db-introspect/internal/config"
	"github.com/semay-cli/db-introspect/internal/db"
	graphqlapi "github.com/semay-cli/db-introspect/internal/graphql"
	httpserver "github.com/semay-cli/db-introspect/internal/http"
	"github.com/semay-cli/db-introspect/internal/introspect"
	"github.com/semay-cli/db-introspect/internal/logging"
)

// Config is the service configuration. Use LoadConfig to read the .env file
// and environment variables, or construct Config directly in a host service.
type Config = internalconfig.Config

// DefaultConfig returns configuration suitable for a local service. Set
// DBDSN before passing it to New, or use LoadConfig to read .env.
func DefaultConfig() Config {
	return Config{
		LogLevel:            "info",
		LogFormat:           "text",
		Address:             ":8080",
		Environment:         "development",
		DBDriver:            "postgres",
		DBMaxOpenConns:      10,
		DBMaxIdleConns:      5,
		DBConnMaxLifetime:   30 * time.Minute,
		DBConnMaxIdleTime:   5 * time.Minute,
		QueryTimeout:        10 * time.Second,
		IntrospectionTTL:    time.Minute,
		MaxPageSize:         1000,
		GraphQLBodyLimit:    1 << 20,
		EnableGraphiQL:      true,
		KeycloakJWKSRefresh: 15 * time.Minute,
	}
}

// LoadConfig loads .env and environment variables using the same rules as the
// standalone server.
func LoadConfig() (Config, error) { return internalconfig.Load() }

// Service owns the read-only GraphQL service and its Fiber application.
type Service struct {
	app           *fiber.App
	server        *httpserver.Server
	database      *db.Database
	authenticator *auth.Verifier
	logger        *slog.Logger
	closeDatabase bool
}

// New opens and pings a database from Config, initializes runtime schema
// discovery, configures optional Keycloak authentication, and builds the
// Fiber application.
func New(config Config) (*Service, error) {
	database, err := db.New(config.DBDriver, config.DBDSN, config.DBMaxOpenConns, config.DBMaxIdleConns, config.DBConnMaxLifetime, config.DBConnMaxIdleTime)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	service, err := newService(config, database, true)
	if err != nil {
		_ = database.Close()
		return nil, err
	}
	return service, nil
}

// NewFromEnv is equivalent to LoadConfig followed by New.
func NewFromEnv() (*Service, error) {
	config, err := LoadConfig()
	if err != nil {
		return nil, err
	}
	return New(config)
}

// NewWithSQLDB embeds the service over an existing database/sql pool. The
// caller owns sqlDB and must close it. Pool sizing and lifetime settings are
// therefore controlled by the caller, while read-only transaction settings
// remain enforced by this package.
func NewWithSQLDB(config Config, sqlDB *sql.DB) (*Service, error) {
	database, err := db.NewFromSQL(sqlDB, config.DBDriver)
	if err != nil {
		return nil, err
	}
	return newService(config, database, false)
}

func newService(config Config, database *db.Database, closeDatabase bool) (*Service, error) {
	logger := config.Logger
	if logger == nil {
		logger = logging.New(config.LogLevel, config.LogFormat, os.Stdout)
	}
	logger.Debug("initializing read-only database introspection service", "driver", config.DBDriver)

	pingContext, cancel := context.WithTimeout(context.Background(), config.QueryTimeout)
	defer cancel()
	if err := database.Ping(pingContext); err != nil {
		logger.Error("database health check failed during startup", "error", err)
		return nil, fmt.Errorf("database is unavailable: %w", err)
	}

	metadata := introspect.NewService(database, config.IntrospectionTTL)
	api, err := graphqlapi.New(database, metadata, config.MaxPageSize)
	if err != nil {
		logger.Error("GraphQL initialization failed", "error", err)
		return nil, fmt.Errorf("initialize GraphQL: %w", err)
	}

	var verifier *auth.Verifier
	if config.KeycloakEnabled {
		verifier, err = auth.New(auth.Config{
			JWKSURL:           config.KeycloakCertificateURL,
			Issuer:            config.KeycloakIssuer,
			ClientID:          config.KeycloakClientID,
			RequiredRole:      config.KeycloakRequiredRole,
			RefreshWindow:     config.KeycloakJWKSRefresh,
			AllowInsecureHTTP: config.KeycloakAllowInsecureHTTP,
			Logger:            logger,
		})
		if err != nil {
			return nil, fmt.Errorf("initialize Keycloak authentication: %w", err)
		}
		keyContext, keyCancel := context.WithTimeout(context.Background(), config.QueryTimeout)
		if err := verifier.Warm(keyContext); err != nil {
			logger.Error("Keycloak signing-key warmup failed", "error", err)
			keyCancel()
			verifier.Close()
			return nil, fmt.Errorf("load Keycloak signing keys: %w", err)
		}
		keyCancel()
	}

	server := httpserver.New(database, api, httpserver.Config{
		Address: config.Address, Environment: config.Environment, QueryTimeout: config.QueryTimeout,
		BodyLimit: config.GraphQLBodyLimit, EnableGraphiQL: config.EnableGraphiQL, Auth: verifier, Logger: logger,
	})
	logger.Info("read-only database introspection service initialized", "driver", config.DBDriver, "address", config.Address, "environment", config.Environment, "keycloak_enabled", config.KeycloakEnabled)
	return &Service{app: server.App(), server: server, database: database, authenticator: verifier, logger: logger, closeDatabase: closeDatabase}, nil
}

// App returns the underlying Fiber application for embedding, custom routes,
// tests, or a host application's listener.
func (s *Service) App() *fiber.App { return s.app }

// Listen starts the configured Fiber HTTP server.
func (s *Service) Listen() error { return s.server.Listen() }

// Close releases the service's Keycloak cache and, for DSN-created services,
// its database pool. A pool passed to NewWithSQLDB remains caller-owned.
func (s *Service) Close() error {
	if s == nil {
		return nil
	}
	if s.authenticator != nil {
		if s.logger != nil {
			s.logger.Debug("closing Keycloak verifier")
		}
		s.authenticator.Close()
	}
	if s.closeDatabase && s.database != nil {
		if s.logger != nil {
			s.logger.Debug("closing database pool")
		}
		return s.database.Close()
	}
	return nil
}
