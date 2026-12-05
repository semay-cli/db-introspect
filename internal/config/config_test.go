package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadReadsDotEnv(t *testing.T) {
	workingDirectory, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	temporaryDirectory := t.TempDir()
	if err := os.Chdir(temporaryDirectory); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(workingDirectory) })

	for _, key := range []string{
		"DB_DSN", "DB_DRIVER", "KEYCLOAK_ENABLED", "KEYCLOAK_CERTIFICATE_URL", "KEYCLOAK_ISSUER", "KEYCLOAK_CLIENT_ID",
		"keycloak.enabled", "keycloak.certificate.url", "keycloak.issuer", "keycloak.client.id",
	} {
		oldValue, wasSet := os.LookupEnv(key)
		_ = os.Unsetenv(key)
		t.Cleanup(func() {
			if wasSet {
				_ = os.Setenv(key, oldValue)
			} else {
				_ = os.Unsetenv(key)
			}
		})
	}
	if err := os.WriteFile(filepath.Join(temporaryDirectory, ".env"), []byte("DB_DRIVER=sqlite3\nDB_DSN=./test.db\nKEYCLOAK_CERTIFICATE_URL=https://keycloak.example.test/certs\nKEYCLOAK_ENABLED=false\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	loaded, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.DBDriver != "sqlite3" || loaded.DBDSN != "./test.db" {
		t.Fatalf(".env values were not loaded: driver=%q dsn=%q", loaded.DBDriver, loaded.DBDSN)
	}
	if loaded.KeycloakEnabled {
		t.Fatal("KEYCLOAK_ENABLED=false should disable authentication even when a certificate URL is configured")
	}
}
