package graphqlapi

import (
	"fmt"
	"strings"

	"github.com/semay-cli/db-introspect/internal/db"
	"github.com/semay-cli/db-introspect/internal/introspect"
)

func buildFilters(table *db.TableMetadata, raw interface{}, placeholder func(int) string, quote func(string) string, firstPosition int) (string, []any, error) {
	if raw == nil {
		return "", nil, nil
	}
	filters, ok := raw.([]interface{})
	if !ok {
		return "", nil, fmt.Errorf("filters must be a list")
	}
	parts := make([]string, 0, len(filters))
	args := make([]any, 0)
	position := firstPosition
	for _, item := range filters {
		filter, ok := item.(map[string]interface{})
		if !ok {
			return "", nil, fmt.Errorf("invalid filter")
		}
		columnName, ok := filter["column"].(string)
		if !ok {
			return "", nil, fmt.Errorf("filter column is required")
		}
		column, err := introspect.FindColumn(table, columnName)
		if err != nil {
			return "", nil, err
		}
		operator, ok := filter["operator"].(string)
		if !ok {
			return "", nil, fmt.Errorf("filter operator is required")
		}
		quoted := quote(column.Name)
		switch operator {
		case "IS_NULL":
			parts = append(parts, quoted+" IS NULL")
		case "IS_NOT_NULL":
			parts = append(parts, quoted+" IS NOT NULL")
		case "EQ", "NE", "GT", "GTE", "LT", "LTE", "LIKE", "ILIKE":
			value, exists := filter["value"]
			if !exists || value == nil {
				return "", nil, fmt.Errorf("filter %s requires a value", operator)
			}
			symbol := map[string]string{"EQ": "=", "NE": "<>", "GT": ">", "GTE": ">=", "LT": "<", "LTE": "<=", "LIKE": "LIKE", "ILIKE": "ILIKE"}[operator]
			if operator == "ILIKE" {
				parts = append(parts, "LOWER("+quoted+") LIKE LOWER("+placeholder(position)+")")
			} else {
				parts = append(parts, quoted+" "+symbol+" "+placeholder(position))
			}
			args = append(args, value)
			position++
		case "IN":
			value, exists := filter["value"].(string)
			if !exists || strings.TrimSpace(value) == "" {
				return "", nil, fmt.Errorf("filter IN requires a comma-separated value")
			}
			values := strings.Split(value, ",")
			placeholders := make([]string, len(values))
			for i, part := range values {
				placeholders[i] = placeholder(position)
				args = append(args, strings.TrimSpace(part))
				position++
			}
			parts = append(parts, quoted+" IN ("+strings.Join(placeholders, ", ")+")")
		default:
			return "", nil, fmt.Errorf("unsupported filter operator %q", operator)
		}
	}
	return strings.Join(parts, " AND "), args, nil
}

func buildOrdering(table *db.TableMetadata, raw interface{}, quote func(string) string) (string, error) {
	if raw == nil {
		return "", nil
	}
	items, ok := raw.([]interface{})
	if !ok {
		return "", fmt.Errorf("orderBy must be a list")
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		order, ok := item.(map[string]interface{})
		if !ok {
			return "", fmt.Errorf("invalid orderBy value")
		}
		columnName, ok := order["column"].(string)
		if !ok {
			return "", fmt.Errorf("orderBy column is required")
		}
		column, err := introspect.FindColumn(table, columnName)
		if err != nil {
			return "", err
		}
		direction, ok := order["direction"].(string)
		if !ok || (direction != "ASC" && direction != "DESC") {
			return "", fmt.Errorf("orderBy direction must be ASC or DESC")
		}
		parts = append(parts, quote(column.Name)+" "+direction)
	}
	return strings.Join(parts, ", "), nil
}
