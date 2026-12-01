package auth

import (
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/lestrrat-go/jwx/v2/jwt"
)

func TestNewRejectsInsecureJWKSUnlessExplicitlyEnabled(t *testing.T) {
	config := Config{JWKSURL: "http://keycloak.example.test/certs", Issuer: "https://keycloak.example.test/realms/demo", ClientID: "client"}
	if _, err := New(config); err == nil {
		t.Fatal("expected HTTP JWKS URL to be rejected")
	}
	verifier, err := New(Config{
		JWKSURL: "http://keycloak.example.test/certs", Issuer: config.Issuer, ClientID: config.ClientID, AllowInsecureHTTP: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	verifier.Close()
}

func TestHasClientAcceptsAudienceOrAuthorizedParty(t *testing.T) {
	token := jwt.New()
	if err := token.Set(jwt.AudienceKey, []string{"client"}); err != nil {
		t.Fatal(err)
	}
	if !hasClient(token, "client") {
		t.Fatal("expected configured audience to be accepted")
	}

	other := jwt.New()
	if err := other.Set("azp", "client"); err != nil {
		t.Fatal(err)
	}
	if !hasClient(other, "client") {
		t.Fatal("expected authorized party to be accepted")
	}
}

func TestMiddlewareRejectsMissingBearerToken(t *testing.T) {
	app := fiber.New()
	app.Use((&Verifier{}).Middleware())
	app.Get("/graphql", func(c fiber.Ctx) error { return c.SendStatus(fiber.StatusOK) })
	response, err := app.Test(httptest.NewRequest("GET", "/graphql", nil), fiber.TestConfig{Timeout: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != fiber.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", response.StatusCode)
	}
}
