package graphqlapi

import (
	"testing"

	"github.com/semay-cli/db-introspect/internal/db"
)

func TestBuildFiltersUsesValidatedQuotedIdentifiersAndParameters(t *testing.T) {
	table := &db.TableMetadata{Schema: "public", Name: "users", Columns: []db.ColumnMetadata{{Name: "email"}, {Name: "id"}}}
	where, args, err := buildFilters(table, []interface{}{map[string]interface{}{"column": "email", "operator": "LIKE", "value": "%@example.com"}}, func(position int) string { return "$" + string(rune('0'+position)) }, func(name string) string { return `"` + name + `"` }, 1)
	if err != nil {
		t.Fatal(err)
	}
	if where != `"email" LIKE $1` {
		t.Fatalf("unexpected where clause: %s", where)
	}
	if len(args) != 1 || args[0] != "%@example.com" {
		t.Fatalf("unexpected args: %#v", args)
	}
}

func TestBuildFiltersRejectsUnknownColumns(t *testing.T) {
	table := &db.TableMetadata{Schema: "public", Name: "users", Columns: []db.ColumnMetadata{{Name: "id"}}}
	_, _, err := buildFilters(table, []interface{}{map[string]interface{}{"column": "not_a_column", "operator": "EQ", "value": "1"}}, func(int) string { return "$1" }, func(name string) string { return name }, 1)
	if err == nil {
		t.Fatal("expected unknown column error")
	}
}
