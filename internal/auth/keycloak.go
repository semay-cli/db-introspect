package auth

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/lestrrat-go/jwx/v2/jwk"
	"github.com/lestrrat-go/jwx/v2/jwt"
)

type Config struct {
	Logger            *slog.Logger
	JWKSURL           string
	Issuer            string
	ClientID          string
	RequiredRole      string
	RefreshWindow     time.Duration
	AllowInsecureHTTP bool
}

type Verifier struct {
	keys         *jwk.Cache
	keysURL      string
	issuer       string
	clientID     string
	requiredRole string
	logger       *slog.Logger
	cancel       context.CancelFunc
}

type Principal struct {
	Subject  string
	Username string
	Email    string
	Roles    []string
	Issuer   string
	ClientID string
	Token    jwt.Token
}

func New(config Config) (*Verifier, error) {
	logger := config.Logger
	if logger == nil {
		logger = slog.Default()
	}
	if strings.TrimSpace(config.JWKSURL) == "" || strings.TrimSpace(config.Issuer) == "" || strings.TrimSpace(config.ClientID) == "" {
		return nil, fmt.Errorf("Keycloak JWKS URL, issuer, and client ID are required")
	}
	parsed, err := url.Parse(config.JWKSURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("invalid Keycloak JWKS URL %q", config.JWKSURL)
	}
	if parsed.Scheme != "https" && !config.AllowInsecureHTTP {
		return nil, fmt.Errorf("Keycloak JWKS URL must use HTTPS; set KEYCLOAK_ALLOW_INSECURE_HTTP=true only for a trusted internal HTTP deployment")
	}
	if config.RefreshWindow <= 0 {
		config.RefreshWindow = 15 * time.Minute
	}

	cacheContext, cancel := context.WithCancel(context.Background())
	cache := jwk.NewCache(cacheContext)
	if err := cache.Register(config.JWKSURL, jwk.WithRefreshInterval(config.RefreshWindow)); err != nil {
		cancel()
		return nil, fmt.Errorf("register Keycloak JWKS URL: %w", err)
	}
	return &Verifier{
		keys: cache, keysURL: config.JWKSURL, issuer: strings.TrimRight(config.Issuer, "/"),
		clientID: config.ClientID, requiredRole: config.RequiredRole, logger: logger, cancel: cancel,
	}, nil
}

func (v *Verifier) Close() {
	if v != nil && v.cancel != nil {
		v.cancel()
	}
}

func (v *Verifier) Warm(ctx context.Context) error {
	if _, err := v.keys.Refresh(ctx, v.keysURL); err != nil {
		return fmt.Errorf("fetch Keycloak JWKS: %w", err)
	}
	return nil
}

func (v *Verifier) Verify(ctx context.Context, rawToken string) (*Principal, error) {
	if len(rawToken) > 64*1024 {
		return nil, fmt.Errorf("bearer token is too large")
	}
	keySet, err := v.keys.Get(ctx, v.keysURL)
	if err != nil {
		return nil, fmt.Errorf("load Keycloak signing keys: %w", err)
	}
	token, err := jwt.Parse([]byte(rawToken), jwt.WithKeySet(keySet), jwt.WithValidate(true), jwt.WithIssuer(v.issuer), jwt.WithRequiredClaim(jwt.ExpirationKey))
	if err != nil {
		return nil, fmt.Errorf("invalid bearer token: %w", err)
	}
	if !hasClient(token, v.clientID) {
		return nil, fmt.Errorf("token was not issued for configured client")
	}
	roles := keycloakRoles(token, v.clientID)
	if v.requiredRole != "" && !contains(roles, v.requiredRole) {
		return nil, fmt.Errorf("token does not contain required role")
	}
	return &Principal{
		Subject: stringClaim(token, "sub"), Username: stringClaim(token, "preferred_username"),
		Email: stringClaim(token, "email"), Roles: roles, Issuer: v.issuer,
		ClientID: v.clientID, Token: token,
	}, nil
}

func (v *Verifier) Middleware() fiber.Handler {
	logger := v.logger
	if logger == nil {
		logger = slog.Default()
	}
	return func(c fiber.Ctx) error {
		// Keep liveness/readiness probes available to the orchestrator. All
		// application routes, including GraphQL and GraphiQL, require a token.
		if c.Path() == "/health" {
			return c.Next()
		}
		parts := strings.Fields(c.Get("Authorization"))
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			logger.Warn("authentication failed", "reason", "missing_or_malformed_bearer_token", "path", c.Path())
			c.Set("WWW-Authenticate", `Bearer realm="db-introspect"`)
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "missing or invalid bearer token"})
		}
		verifyContext, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		principal, err := v.Verify(verifyContext, parts[1])
		if err != nil {
			logger.Warn("authentication failed", "reason", "invalid_bearer_token", "path", c.Path(), "error", err)
			c.Set("WWW-Authenticate", `Bearer error="invalid_token"`)
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "invalid bearer token"})
		}
		c.Locals("auth.principal", principal)
		return c.Next()
	}
}

func hasClient(token jwt.Token, clientID string) bool {
	if slices.Contains(token.Audience(), clientID) {
		return true
	}
	value, ok := token.Get("azp")
	return ok && value == clientID
}

func keycloakRoles(token jwt.Token, clientID string) []string {
	roles := append([]string(nil), claimStringSlice(token, "realm_access", "roles")...)
	roles = append(roles, claimStringSlice(token, "resource_access", clientID, "roles")...)
	return roles
}

func claimStringSlice(token jwt.Token, path ...string) []string {
	var current any = token
	for _, key := range path {
		if nested, ok := current.(jwt.Token); ok {
			current, _ = nested.Get(key)
			continue
		}
		object, ok := current.(map[string]any)
		if !ok {
			return nil
		}
		current = object[key]
	}
	if values, ok := current.([]string); ok {
		return values
	}
	values, ok := current.([]any)
	if !ok {
		return nil
	}
	result := make([]string, 0, len(values))
	for _, value := range values {
		if text, ok := value.(string); ok {
			result = append(result, text)
		}
	}
	return result
}

func stringClaim(token jwt.Token, name string) string {
	value, _ := token.Get(name)
	text, _ := value.(string)
	return text
}

func contains(values []string, target string) bool {
	return slices.Contains(values, target)
}
