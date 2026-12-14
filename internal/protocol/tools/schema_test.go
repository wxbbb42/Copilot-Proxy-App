package tools

import "testing"

func TestSchemaMetadataAndUserFields(t *testing.T) {
	input := object{"type": "OBJECT", "$schema": "draft", "properties": object{"$id": object{"type": "STRING"}, "type": object{"type": "NUMBER"}}}
	got := NormalizeSchema(input).(object)
	props := got["properties"].(object)
	if got["type"] != "object" || got["$schema"] != nil || props["$id"].(object)["type"] != "string" || props["type"].(object)["type"] != "number" || input["type"] != "OBJECT" {
		t.Fatal(got)
	}
	f := object{"parameters": object{"type": "object"}}
	if !EnsureRootProperties(f) || EnsureRootProperties(f) {
		t.Fatal("root normalization must be idempotent")
	}
}
func TestStableToolAliases(t *testing.T) {
	const original = "tool:with spaces"
	a, err := NewNames([]string{original, "ok"})
	if err != nil {
		t.Fatal(err)
	}
	reserved := a.Wire(original)
	b, err := NewNames([]string{original, reserved, original})
	if err != nil || b.Wire(reserved) != reserved || b.Wire(original) == reserved || b.Original(b.Wire(original)) != original {
		t.Fatal(b, err)
	}
}
