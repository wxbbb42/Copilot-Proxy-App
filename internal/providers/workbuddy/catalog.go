package workbuddy

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode"

	catalog "github.com/wxbbb42/Copilot-Proxy-App/internal/models"
	"github.com/wxbbb42/Copilot-Proxy-App/internal/protocol/jsonx"
)

const OwnerField = "KOBASHI_WORKBUDDY_OWNER"
const OwnerValue = "v1"
const UpstreamField = "KOBASHI_WORKBUDDY_MODEL"

type Model struct {
	ID, ClientID, Name, Format, Endpoint string
	Model                                object
	Input, Output                        int
	Efforts                              []string
}

func workbuddyResponsesEndpoint(model object) string {
	for _, path := range jsonx.StringsOf(model["supported_endpoints"]) {
		clean := strings.TrimRight(strings.SplitN(path, "?", 2)[0], "/")
		if clean == "/responses" || clean == "/v1/responses" {
			return clean
		}
	}
	return ""
}

func workbuddyChatEndpoint(model object) string {
	for _, path := range jsonx.StringsOf(model["supported_endpoints"]) {
		clean := strings.TrimRight(strings.SplitN(path, "?", 2)[0], "/")
		if clean == "/chat/completions" || clean == "/v1/chat/completions" {
			return clean
		}
	}
	return ""
}

func workbuddyTransport(model object) (string, string) {
	if endpoint := workbuddyResponsesEndpoint(model); endpoint != "" {
		return "responses", endpoint
	}
	id, vendor := strings.ToLower(jsonx.String(model["id"])), strings.ToLower(jsonx.String(model["vendor"]))
	if (strings.HasPrefix(id, "gemini-") || vendor == "google") && strings.HasPrefix(id, "gemini-") {
		if endpoint := workbuddyChatEndpoint(model); endpoint != "" {
			return "chat", endpoint
		}
	}
	return "", ""
}

// WorkBuddy AI 5.12.3 speaks the Responses wire natively for custom models.
// Only publish account-visible Copilot models that declare the complete
// streaming/tool contract; the official WorkBuddy harness remains the caller.
func Models(raw []object) []Model {
	out := []Model{}
	seen := map[string]bool{}
	for _, model := range raw {
		id := strings.TrimSpace(jsonx.String(model["id"]))
		if id == "" || seen[id] || catalog.FastBaseID(id) != "" || !catalog.ValidID.MatchString(id) {
			continue
		}
		if jsonx.Nested(model, "capabilities", "type") != "chat" ||
			jsonx.Nested(model, "capabilities", "supports", "streaming") != true ||
			jsonx.Nested(model, "capabilities", "supports", "tool_calls") != true {
			continue
		}
		if picker, ok := model["model_picker_enabled"]; ok && picker != true {
			continue
		}
		if policy := strings.ToLower(jsonx.String(jsonx.Nested(model, "policy", "state"))); policy != "" && policy != "enabled" {
			continue
		}
		if catalog.InternalModel.MatchString(id + " " + jsonx.String(model["name"]) + " " + jsonx.String(model["description"])) {
			continue
		}
		format, endpoint := workbuddyTransport(model)
		if endpoint == "" {
			continue
		}
		input := catalog.TokenLimit(model, false, "max_prompt_tokens", "max_context_window_tokens")
		output := catalog.TokenLimit(model, false, "max_output_tokens")
		if input <= 0 || output <= 0 {
			continue
		}
		name := strings.TrimSpace(jsonx.String(model["name"]))
		if name == "" {
			name = id
		}
		efforts := []string{}
		for _, allowed := range catalog.ProtocolValues["reasoning.effort"] {
			for _, advertised := range jsonx.StringsOf(catalog.AdvertisedEfforts(model)) {
				if strings.EqualFold(allowed, advertised) && !jsonx.Contains(efforts, allowed) {
					efforts = append(efforts, allowed)
				}
			}
		}
		out = append(out, Model{ID: id, Name: name, Format: format, Endpoint: endpoint, Model: model, Input: input, Output: output, Efforts: efforts})
		seen[id] = true
	}
	sort.SliceStable(out, func(i, j int) bool { return catalog.Less(out[i].ID, out[j].ID) })
	_, _ = AssignWorkBuddyClientIDs(out, nil)
	return out
}

func DisplayAlias(name, upstream string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, name)
	name = strings.Join(strings.Fields(strings.ReplaceAll(strings.TrimSpace(name), ":", " –")), " ")
	if name == "" {
		name = upstream
	}
	runes := []rune(name)
	if len(runes) > 80 {
		name = strings.TrimSpace(string(runes[:80]))
	}
	return name + " · Bifröst"
}

func WorkbuddyAliasFallback(base, upstream string, used map[string]bool) string {
	hash := catalog.Digest(upstream)
	for length := 6; length <= 16; length += 2 {
		candidate := fmt.Sprintf("%s (%s)", base, hash[:length])
		if !used[candidate] {
			return candidate
		}
	}
	for suffix := 2; ; suffix++ {
		candidate := fmt.Sprintf("%s (%s-%d)", base, hash[:16], suffix)
		if !used[candidate] {
			return candidate
		}
	}
}

// Persisted routes keep a clean WorkBuddy-facing ID stable even if a future
// Copilot catalog changes only the display name. The map is client ID ->
// upstream model ID. Every other model receives a deterministic friendly ID.
func AssignWorkBuddyClientIDs(models []Model, persisted map[string]string) ([]Model, error) {
	used := map[string]bool{}
	byUpstream := map[string]string{}
	for client, upstream := range persisted {
		client, upstream = strings.TrimSpace(client), strings.TrimSpace(upstream)
		if client == "" || upstream == "" || strings.Contains(client, ":") {
			return nil, errors.New("invalid WorkBuddy model route journal")
		}
		if previous := byUpstream[upstream]; previous != "" && previous != client {
			return nil, fmt.Errorf("WorkBuddy model %q has multiple client aliases", upstream)
		}
		if used[client] {
			return nil, fmt.Errorf("duplicate WorkBuddy client alias %q", client)
		}
		used[client], byUpstream[upstream] = true, client
	}
	for i := range models {
		models[i].ClientID = byUpstream[models[i].ID]
	}
	for i := range models {
		if models[i].ClientID != "" {
			continue
		}
		client := DisplayAlias(models[i].Name, models[i].ID)
		if used[client] {
			client = WorkbuddyAliasFallback(client, models[i].ID, used)
		}
		models[i].ClientID = client
		used[client] = true
	}
	return models, nil
}

func RouteClientID(model Model) string {
	if model.ClientID != "" {
		return model.ClientID
	}
	return model.ID
}

func workbuddyDefaultEffort(values []string) string {
	for _, preferred := range []string{"high", "medium", "low", "xhigh", "max", "minimal", "none"} {
		if jsonx.Contains(values, preferred) {
			return preferred
		}
	}
	return ""
}

func ModelDefaultEffort(model Model) string {
	if strings.HasPrefix(strings.ToLower(model.ID), "gemini-") && jsonx.Contains(model.Efforts, "medium") {
		return "medium"
	}
	return workbuddyDefaultEffort(model.Efforts)
}

func WorkbuddyVendor(model Model) string {
	id := strings.ToLower(model.ID)
	switch {
	case strings.HasPrefix(id, "mai-"):
		return "Microsoft"
	case strings.HasPrefix(id, "gemini-"):
		return "Google"
	case strings.HasPrefix(id, "grok-"):
		return "xAI"
	case strings.HasPrefix(id, "gpt-") || strings.HasPrefix(id, "o1-") || strings.HasPrefix(id, "o3-"):
		return "OpenAI"
	}
	if vendor := strings.TrimSpace(jsonx.String(model.Model["vendor"])); vendor != "" {
		return vendor
	}
	return "Bifröst"
}

func ConfigEntries(models []Model, gateway, key string) ([]object, error) {
	if len(models) == 0 {
		return nil, errors.New("no_workbuddy_models")
	}
	out := make([]object, 0, len(models))
	for _, model := range models {
		clientID := RouteClientID(model)
		entry := object{
			"id":                clientID,
			"name":              clientID,
			"vendor":            WorkbuddyVendor(model),
			"url":               gateway,
			"apiKey":            key,
			"api":               "openai-responses",
			"supportsToolCall":  true,
			"supportsImages":    jsonx.Nested(model.Model, "capabilities", "supports", "vision") == true,
			"supportsReasoning": len(model.Efforts) > 0,
			"onlyReasoning":     len(model.Efforts) > 0 && !jsonx.Contains(model.Efforts, "none"),
			"maxInputTokens":    model.Input,
			"maxOutputTokens":   model.Output,
			"relatedModels":     object{"lite": clientID, "reasoning": clientID},
			OwnerField:          OwnerValue,
			UpstreamField:       model.ID,
		}
		if strings.HasPrefix(strings.ToLower(model.ID), "mai-") {
			entry["iconUrl"] = "https://cdn.jsdelivr.net/npm/@lobehub/icons-static-png@2.13.0/dark/microsoft-color.png"
		}
		if len(model.Efforts) > 0 {
			efforts := make([]any, len(model.Efforts))
			for i, effort := range model.Efforts {
				efforts[i] = effort
			}
			entry["reasoning"] = object{
				"defaultEffort":      ModelDefaultEffort(model),
				"supportedEfforts":   efforts,
				"canDisableThinking": jsonx.Contains(model.Efforts, "none"),
				"summary":            "auto",
			}
		}
		out = append(out, entry)
	}
	return out, nil
}

func ResolveWorkBuddyModel(models []Model, requested string) *Model {
	id := strings.TrimSpace(strings.TrimPrefix(requested, "custom-local:"))
	for i := range models {
		if RouteClientID(models[i]) == id || models[i].ID == id {
			route := models[i]
			route.ClientID = id
			return &route
		}
	}
	// Old conversations can outlive an ownership journal. Only accept the
	// exact former spelling of an existing alias, after checking exact IDs.
	if strings.Contains(id, " · Kobashi") {
		renamed := strings.Replace(id, " · Kobashi", " · Bifröst", 1)
		for _, m := range models {
			if RouteClientID(m) == renamed {
				m.ClientID = id
				return &m
			}
		}
	}
	return nil
}

type object = map[string]any
