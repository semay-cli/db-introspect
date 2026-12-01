package db

import "testing"

func TestValidateReadOnlyStatement(t *testing.T) {
	allowed := []string{"SELECT 1", "/* comment */ SELECT 1", "SHOW search_path", "PRAGMA query_only"}
	for _, statement := range allowed {
		if err := ValidateReadOnlyStatement(statement); err != nil {
			t.Errorf("%q rejected: %v", statement, err)
		}
	}
	rejected := []string{"INSERT INTO users VALUES (1)", "UPDATE users SET name = 'x'", "DELETE FROM users", "DROP TABLE users", "ALTER TABLE users ADD x int", "CREATE TABLE users (id int)", "TRUNCATE users", "GRANT SELECT ON users TO app", "REVOKE SELECT ON users FROM app", "SELECT 1; DROP TABLE users"}
	for _, statement := range rejected {
		if err := ValidateReadOnlyStatement(statement); err == nil {
			t.Errorf("%q was accepted", statement)
		}
	}
}
