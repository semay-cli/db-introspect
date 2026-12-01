package main

import (
	"context"
	"log"

	"github.com/semay-cli/db-introspect/internal/auth"
	"github.com/semay-cli/db-introspect/internal/config"
	"github.com/semay-cli/db-introspect/internal/db"
	graphqlapi "github.com/semay-cli/db-introspect/internal/graphql"
	"github.com/semay-cli/db-introspect/internal/http"
	"github.com/semay-cli/db-introspect/internal/introspect"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("load configuration: %v", err)
	}
	database, err := db.New(cfg.DBDriver, cfg.DBDSN, cfg.DBMaxOpenConns, cfg.DBMaxIdleConns, cfg.DBConnMaxLifetime, cfg.DBConnMaxIdleTime)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer database.Close()

	pingContext, cancel := context.WithTimeout(context.Background(), cfg.QueryTimeout)
	defer cancel()
	if err := database.Ping(pingContext); err != nil {
		log.Fatalf("database is unavailable: %v", err)
	}

	metadata := introspect.NewService(database, cfg.IntrospectionTTL)
	api, err := graphqlapi.New(database, metadata, cfg.MaxPageSize)
	if err != nil {
		log.Fatalf("initialize GraphQL: %v", err)
	}
	var verifier *auth.Verifier
	if cfg.KeycloakEnabled {
		verifier, err = auth.New(auth.Config{
			JWKSURL:           cfg.KeycloakCertificateURL,
			Issuer:            cfg.KeycloakIssuer,
			ClientID:          cfg.KeycloakClientID,
			RequiredRole:      cfg.KeycloakRequiredRole,
			RefreshWindow:     cfg.KeycloakJWKSRefresh,
			AllowInsecureHTTP: cfg.KeycloakAllowInsecureHTTP,
		})
		if err != nil {
			log.Fatalf("initialize Keycloak authentication: %v", err)
		}
		defer verifier.Close()
		keyContext, keyCancel := context.WithTimeout(context.Background(), cfg.QueryTimeout)
		if err := verifier.Warm(keyContext); err != nil {
			keyCancel()
			log.Fatalf("load Keycloak signing keys: %v", err)
		}
		keyCancel()
	}
	server := httpserver.New(database, api, httpserver.Config{
		Address: cfg.Address, Environment: cfg.Environment, QueryTimeout: cfg.QueryTimeout,
		BodyLimit: cfg.GraphQLBodyLimit, EnableGraphiQL: cfg.EnableGraphiQL, Auth: verifier,
	})
	log.Printf("read-only database introspection service listening on %s", cfg.Address)
	if err := server.Listen(); err != nil {
		log.Fatalf("server stopped: %v", err)
	}
}
