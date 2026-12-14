package antigravity

import (
	"errors"
	"sort"
	"strings"

	catalog "github.com/wxbbb42/Copilot-Proxy-App/internal/models"
	"github.com/wxbbb42/Copilot-Proxy-App/internal/protocol/jsonx"
)

// Enterprise Gateway model fields and the @effort/display-name convention are
// adapted from CC Switch (MIT), live/project/agy.rs. See THIRD_PARTY_NOTICES.md.

type Model struct {
	ID, Name, Effort, Endpoint string
	Model                      object
	Context, Input, Output     int
}

func Models(raw []object) []Model {
	out := []Model{}
	seen := map[string]bool{}
	for _, m := range raw {
		id := jsonx.String(m["id"])
		if seen[id] || !catalog.ValidID.MatchString(id) || !strings.HasPrefix(strings.ToLower(id), "gemini-") {
			continue
		}
		if vendor := strings.ToLower(jsonx.String(m["vendor"])); vendor != "google" {
			continue
		}
		if jsonx.Nested(m, "capabilities", "type") != "chat" || jsonx.Nested(m, "capabilities", "supports", "streaming") != true || jsonx.Nested(m, "capabilities", "supports", "tool_calls") != true {
			continue
		}
		if picker, ok := m["model_picker_enabled"]; ok && picker != true {
			continue
		}
		if policy := jsonx.String(jsonx.Nested(m, "policy", "state")); policy != "" && policy != "enabled" {
			continue
		}
		if catalog.InternalModel.MatchString(id + " " + jsonx.String(m["name"]) + " " + jsonx.String(m["description"])) {
			continue
		}
		endpoint := ""
		for _, p := range jsonx.StringsOf(m["supported_endpoints"]) {
			if p == "/chat/completions" || p == "/v1/chat/completions" {
				endpoint = p
				break
			}
		}
		if endpoint == "" {
			continue
		}
		context := catalog.TokenLimit(m, false, "max_context_window_tokens", "max_prompt_tokens")
		input := catalog.TokenLimit(m, false, "max_prompt_tokens", "max_context_window_tokens")
		output := catalog.TokenLimit(m, false, "max_output_tokens")
		// agy requires a usable input budget (context >= 2 * output). Never
		// invent a window for a newly discovered model with missing limits.
		if context <= 0 || input <= 0 || output <= 0 {
			continue
		}
		output = min(output, context/2)
		if output <= 0 {
			continue
		}
		name := jsonx.String(m["name"])
		if name == "" {
			name = id
		}
		base := Model{ID: id, Name: name, Endpoint: endpoint, Model: m, Context: context, Input: input, Output: output}
		levels := jsonx.StringsOf(catalog.AdvertisedEfforts(m))
		added := false
		for _, level := range []string{"low", "medium", "high", "xhigh", "max"} {
			if !jsonx.Contains(levels, level) {
				continue
			}
			variant := base
			variant.ID = id + "@" + level
			variant.Effort = level
			variant.Name = name + " (" + map[string]string{"low": "Low", "medium": "Medium", "high": "High", "xhigh": "XHigh", "max": "Max"}[level] + ")"
			out = append(out, variant)
			added = true
		}
		if !added {
			out = append(out, base)
		}
		seen[id] = true
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Model["id"] == out[j].Model["id"] {
			return false
		}
		return catalog.NaturalDescending(jsonx.String(out[i].Model["id"]), jsonx.String(out[j].Model["id"]))
	})
	return out
}

func ConfigModels(models []Model, protocol string) (object, error) {
	if len(models) == 0 {
		return nil, errors.New("no_antigravity_models")
	}
	list := []any{}
	defaultID := models[0].ID
	first := models[0].Model["id"]
	for _, m := range models {
		entry := object{"modelId": m.ID, "displayName": m.Name, "maxTokens": m.Context, "maxOutputTokens": m.Output}
		if protocol == "genai" && jsonx.Nested(m.Model, "capabilities", "supports", "vision") == true {
			entry["supportsImages"] = true
		}
		if m.Effort != "" {
			entry["supportsThinking"] = true
		}
		if m.Model["id"] == first && m.Effort == "medium" {
			defaultID = m.ID
		}
		list = append(list, entry)
	}
	return object{"defaultModelId": defaultID, "list": list}, nil
}

func PublicModel(m Model) object {
	return object{"name": "models/" + m.ID, "displayName": m.Name, "inputTokenLimit": m.Input, "outputTokenLimit": m.Output, "thinking": m.Effort != "", "supportedGenerationMethods": []string{"generateContent", "streamGenerateContent", "countTokens"}}
}

func ResolveModel(models []Model, id string) *Model {
	for i := range models {
		if models[i].ID == id {
			return &models[i]
		}
	}
	// Retain the exact base ID for an existing conversation; aliases remain
	// an explicit effort selection, never an arbitrary cross-model fallback.
	for _, m := range models {
		if jsonx.String(m.Model["id"]) == id {
			m.ID = id
			m.Name = jsonx.String(m.Model["name"])
			m.Effort = ""
			return &m
		}
	}
	return nil
}

type object = map[string]any
