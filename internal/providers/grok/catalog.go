package grok

import (
	"regexp"
	"strings"

	catalog "github.com/wxbbb42/Copilot-Proxy-App/internal/models"
	"github.com/wxbbb42/Copilot-Proxy-App/internal/protocol/jsonx"
)

var GrokModelID = regexp.MustCompile(`(?i)^(?:x[.-]?ai/)?grok(?:[-.][a-z0-9][a-z0-9._-]*)?$`)
var grokVendor = regexp.MustCompile(`(?i)^x[ .-]?ai$`)

func Endpoints(model object) []string {
	value, ok := model["supported_endpoints"]
	if !ok || value == nil {
		return []string{"/chat/completions"}
	}
	out := []string{}
	for _, path := range jsonx.StringsOf(value) {
		if jsonx.Contains([]string{"/v1/chat/completions", "/chat/completions", "/v1/responses", "/responses"}, path) && !jsonx.Contains(out, path) {
			out = append(out, path)
		}
	}
	return out
}
func SelectModels(raw []object) []object {
	out := []object{}
	seen := map[string]bool{}
	for _, model := range raw {
		id := jsonx.String(model["id"])
		if seen[id] || !GrokModelID.MatchString(id) {
			continue
		}
		owner := jsonx.String(model["vendor"])
		if owner == "" {
			owner = strings.SplitN(id, "/", 2)[0]
		}
		if !grokVendor.MatchString(strings.TrimSpace(owner)) {
			continue
		}
		if jsonx.Nested(model, "capabilities", "type") != "chat" || jsonx.Nested(model, "capabilities", "supports", "streaming") == false || jsonx.Nested(model, "capabilities", "supports", "tool_calls") == false || len(Endpoints(model)) == 0 {
			continue
		}
		if value, ok := model["model_picker_enabled"]; ok && value != true {
			continue
		}
		if state := jsonx.String(jsonx.Nested(model, "policy", "state")); state != "" && state != "enabled" {
			continue
		}
		if catalog.InternalModel.MatchString(id + " " + jsonx.String(model["name"]) + " " + jsonx.String(model["description"])) {
			continue
		}
		seen[id] = true
		out = append(out, model)
	}
	return out
}
func ListModels(raw []object) object {
	data := []any{}
	for _, model := range SelectModels(raw) {
		id := jsonx.String(model["id"])
		name := jsonx.String(model["name"])
		if name == "" {
			name = id
		}
		row := object{"id": id, "object": "model", "created": jsonx.Number(model["created"]), "owned_by": "xai", "display_name": name, "supported_endpoints": Endpoints(model)}
		if vision, ok := jsonx.Nested(model, "capabilities", "supports", "vision").(bool); ok {
			row["supports_vision"] = vision
		}
		if value := catalog.AdvertisedEfforts(model); jsonx.Array(value) != nil {
			efforts := []string{}
			for _, e := range jsonx.StringsOf(value) {
				if e != "" && !jsonx.Contains(efforts, e) {
					efforts = append(efforts, e)
				}
			}
			row["reasoning_efforts"] = efforts
		}
		if n := catalog.TokenLimit(model, false, "max_context_window_tokens", "max_prompt_tokens"); n > 0 {
			row["context_window"] = n
		}
		data = append(data, row)
	}
	return object{"object": "list", "data": data}
}

type object = map[string]any
