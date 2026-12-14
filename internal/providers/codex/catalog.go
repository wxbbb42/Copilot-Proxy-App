package codex

import (
	"regexp"
	"sort"
	"strings"

	catalog "github.com/wxbbb42/Copilot-Proxy-App/internal/models"
	"github.com/wxbbb42/Copilot-Proxy-App/internal/protocol/jsonx"
)

var internalModelPattern = regexp.MustCompile(`(?i)\binternal(?:\s+only)?\b`)
var openAIIDPattern = regexp.MustCompile(`(?i)^(?:gpt(?:-|$)|o\d+(?:-|$))`)
var openAIVendorPattern = regexp.MustCompile(`(?i)\bopenai\b`)

func SelectModels(models []object) []object {
	public := map[string]bool{}
	for _, m := range models {
		if Compatible(m) && openAIModel(m) && !InternalModel(m) {
			public[jsonx.String(m["id"])] = true
		}
	}
	seen := map[string]bool{}
	out := []object{}
	for _, m := range models {
		id := strings.TrimSpace(jsonx.String(m["id"]))
		vendor := strings.ToLower(jsonx.String(m["vendor"]))
		if !Compatible(m) || seen[id] {
			continue
		}
		pairedFast := public[catalog.FastBaseID(jsonx.String(m["id"]))] && (openAIModel(m) || vendor == "experimental")
		if (!openAIModel(m) || InternalModel(m)) && !pairedFast {
			continue
		}
		seen[id] = true
		out = append(out, m)
	}
	sort.SliceStable(out, func(i, j int) bool { return catalog.Less(jsonx.String(out[i]["id"]), jsonx.String(out[j]["id"])) })
	return out
}
func Compatible(m object) bool {
	if strings.TrimSpace(jsonx.String(m["id"])) == "" {
		return false
	}
	if picker, ok := m["model_picker_enabled"]; ok && picker != true {
		return false
	}
	if policy := strings.ToLower(jsonx.String(jsonx.Nested(m, "policy", "state"))); policy != "" && policy != "enabled" {
		return false
	}
	return jsonx.Contains(jsonx.StringsOf(m["supported_endpoints"]), "/responses") && jsonx.Nested(m, "capabilities", "type") == "chat" && jsonx.Nested(m, "capabilities", "supports", "streaming") == true && jsonx.Nested(m, "capabilities", "supports", "tool_calls") == true
}
func openAIModel(m object) bool {
	vendor := jsonx.String(m["vendor"])
	return openAIVendorPattern.MatchString(vendor) || (vendor == "" && openAIIDPattern.MatchString(jsonx.String(m["id"])))
}
func InternalModel(m object) bool {
	return internalModelPattern.MatchString(jsonx.String(m["id"]) + " " + jsonx.String(m["name"]) + " " + jsonx.String(m["description"]))
}

type object = map[string]any
