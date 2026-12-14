package tools

import (
	"strings"

	"github.com/wxbbb42/Copilot-Proxy-App/internal/protocol/jsonx"
)

func NormalizeSchema(value any) any { return normalizeSchemaValue(value, false) }

// Copilot's Gemini Chat endpoint rejects a root object without a properties
// map (including Desktop's zero-argument list_plugin_accounts). An empty map
// has the same JSON Schema semantics as an omitted one. Nested open maps,
// additionalProperties, required fields and existing declarations stay intact.
func EnsureRootProperties(function object) bool {
	root := jsonx.Object(function["parameters"])
	if root["type"] != "object" {
		return false
	}
	if _, present := root["properties"]; present {
		return false
	}
	root["properties"] = object{}
	return true
}

func normalizeSchemaValue(value any, propertyNames bool) any {
	switch v := value.(type) {
	case object:
		out := object{}
		for k, x := range v {
			if !propertyNames && jsonx.Contains([]string{"propertyOrdering", "$schema", "$id", "$anchor", "$comment"}, k) {
				continue
			}
			if !propertyNames && k == "type" {
				if s, ok := x.(string); ok {
					x = strings.ToLower(s)
				}
			}
			childProperties := !propertyNames && jsonx.Contains([]string{"properties", "patternProperties", "$defs", "definitions"}, k)
			out[k] = normalizeSchemaValue(x, childProperties)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = normalizeSchemaValue(x, false)
		}
		return out
	default:
		return value
	}
}
