package httpserver

import (
	"context"
	"encoding/json"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/graphql-go/graphql"
	"github.com/semay-cli/db-introspect/internal/auth"
	"github.com/semay-cli/db-introspect/internal/db"
	graphqlapi "github.com/semay-cli/db-introspect/internal/graphql"
)

type Config struct {
	Address        string
	Environment    string
	QueryTimeout   time.Duration
	BodyLimit      int
	EnableGraphiQL bool
	Auth           *auth.Verifier
	Logger         *slog.Logger
}

type Server struct {
	app      *fiber.App
	database *db.Database
	api      *graphqlapi.API
	config   Config
	logger   *slog.Logger
}

type graphQLRequest struct {
	Query         string         `json:"query"`
	OperationName string         `json:"operationName"`
	Variables     map[string]any `json:"variables"`
}

func New(database *db.Database, api *graphqlapi.API, config Config) *Server {
	app := fiber.New(fiber.Config{BodyLimit: config.BodyLimit})
	logger := config.Logger
	if logger == nil {
		logger = slog.Default()
	}
	server := &Server{app: app, database: database, api: api, config: config, logger: logger}
	app.Use(server.requestLogger)
	if config.Auth != nil {
		app.Use(config.Auth.Middleware())
	}
	app.Get("/health", server.health)
	app.Post("/graphql", server.graphql)
	if config.Environment != "production" && config.EnableGraphiQL {
		app.Get("/graphiql", func(c fiber.Ctx) error {
			c.Set(fiber.HeaderContentType, fiber.MIMETextHTMLCharsetUTF8)
			return c.SendString(graphiqlHTML)
		})
	}
	return server
}

func (s *Server) App() *fiber.App { return s.app }

func (s *Server) Listen() error { return s.app.Listen(normalizeListenAddress(s.config.Address)) }

func (s *Server) requestLogger(c fiber.Ctx) error {
	started := time.Now()
	err := c.Next()
	attributes := []any{
		"method", c.Method(),
		"path", c.Path(),
		"status", c.Response().StatusCode(),
		"duration_ms", time.Since(started).Milliseconds(),
	}
	if err != nil {
		attributes = append(attributes, "error", err)
		s.logger.Error("http request failed", attributes...)
		return err
	}
	s.logger.Info("http request", attributes...)
	return nil
}

func normalizeListenAddress(address string) string {
	address = strings.TrimSpace(address)
	if address == "" {
		return ":8080"
	}
	if strings.HasPrefix(address, ":") || strings.Contains(address, ":") {
		return address
	}
	if _, err := strconv.Atoi(address); err == nil {
		return ":" + address
	}
	return address
}

func (s *Server) health(c fiber.Ctx) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := s.database.Ping(ctx); err != nil {
		s.logger.Error("health check failed", "error", err)
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"status": "unhealthy", "error": err.Error()})
	}
	return c.JSON(fiber.Map{"status": "ok"})
}

func (s *Server) graphql(c fiber.Ctx) error {
	var request graphQLRequest
	if err := json.Unmarshal(c.Body(), &request); err != nil {
		s.logger.Warn("invalid GraphQL request body", "error", err)
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"errors": []fiber.Map{{"message": "invalid GraphQL request body"}}})
	}
	if request.Query == "" {
		s.logger.Warn("GraphQL request missing query")
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"errors": []fiber.Map{{"message": "GraphQL query is required"}}})
	}
	ctx, cancel := context.WithTimeout(context.Background(), s.config.QueryTimeout)
	defer cancel()
	result := graphql.Do(graphql.Params{Schema: s.api.Schema(), RequestString: request.Query, VariableValues: request.Variables, OperationName: request.OperationName, Context: ctx})
	if result == nil {
		s.logger.Error("GraphQL execution returned no result")
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"errors": []fiber.Map{{"message": "GraphQL execution returned no result"}}})
	}
	if len(result.Errors) > 0 {
		s.logger.Warn("GraphQL request returned errors", "error_count", len(result.Errors), "first_error", result.Errors[0].Message, "operation", request.OperationName)
	}
	c.Set(fiber.HeaderContentType, fiber.MIMEApplicationJSONCharsetUTF8)
	return c.Status(fiber.StatusOK).JSON(result)
}

const graphiqlHTML = `<!doctype html>
<html><head><meta charset="utf-8"><title>GraphiQL</title>
<style>html,body,#graphiql{height:100%;margin:0;width:100%;overflow:hidden}</style>
<link rel="stylesheet" href="https://unpkg.com/graphiql@3/graphiql.min.css"></head>
<body><div id="graphiql">Loading GraphiQL…</div>
<script crossorigin src="https://unpkg.com/react@18/umd/react.production.min.js"></script>
<script crossorigin src="https://unpkg.com/react-dom@18/umd/react-dom.production.min.js"></script>
<script src="https://unpkg.com/graphiql@3/graphiql.min.js"></script>
<script>const fetcher=GraphiQL.createFetcher({url:'/graphql'});ReactDOM.createRoot(document.getElementById('graphiql')).render(React.createElement(GraphiQL,{fetcher}));</script>
</body></html>`
