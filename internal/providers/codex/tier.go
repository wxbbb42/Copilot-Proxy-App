package codex

import (
	"strings"

	catalog "github.com/wxbbb42/Copilot-Proxy-App/internal/models"
	"github.com/wxbbb42/Copilot-Proxy-App/internal/protocol/jsonx"
	"github.com/wxbbb42/Copilot-Proxy-App/internal/protocol/responses"
)

func supportsBaseCapabilities(base, fast object) bool {
	available := catalog.Efforts(fast)
	for _, effort := range catalog.Efforts(base) {
		if !jsonx.Contains(available, effort) {
			return false
		}
	}
	for _, key := range []string{"max_context_window_tokens", "max_prompt_tokens", "max_output_tokens"} {
		if required := jsonx.Number(jsonx.Nested(base, "capabilities", "limits", key)); required > 0 && jsonx.Number(jsonx.Nested(fast, "capabilities", "limits", key)) < required {
			return false
		}
	}
	for _, key := range []string{"vision", "parallel_tool_calls", "structured_outputs"} {
		if jsonx.Nested(base, "capabilities", "supports", key) == true && jsonx.Nested(fast, "capabilities", "supports", key) != true {
			return false
		}
	}
	return true
}
func FindFastModel(id string, models []object) object {
	if id == "" || strings.HasSuffix(id, "-fast-fast") {
		return nil
	}
	baseID := catalog.FastBaseID(id)
	if baseID == "" {
		baseID = id
	}
	var base, fast object
	for _, model := range SelectModels(models) {
		if model["id"] == baseID {
			base = model
		}
		if model["id"] == baseID+"-fast" {
			fast = model
		}
	}
	if base == nil || fast == nil {
		return nil
	}
	if id == jsonx.String(fast["id"]) || supportsBaseCapabilities(base, fast) {
		return fast
	}
	return nil
}

// VerifiedField is also consumed by the retained compatibility fixtures.
const VerifiedField = "kobashi_verified"

func ResolveServiceTier(body object, models []object) (object, responses.ModelAlias, object) {
	verified := []object{}
	for _, m := range models {
		if jsonx.Object(m[VerifiedField]) != nil {
			verified = append(verified, m)
		}
	}
	id := jsonx.String(body["model"])
	alias := responses.ModelAlias{}
	if catalog.FastBaseID(id) != "" {
		if fast := FindFastModel(id, verified); fast != nil && fast["id"] == id {
			alias = responses.ModelAlias{From: catalog.FastBaseID(id), To: id}
		}
	}
	tier, exists := body["service_tier"]
	if !exists {
		return body, alias, nil
	}
	standard := tier == nil || tier == "default" || tier == "auto"
	target := id
	failure := func(message string) (object, responses.ModelAlias, object) {
		return body, alias, object{"type": "invalid_request_error", "code": "unsupported_value", "param": "service_tier", "message": message}
	}
	if !standard {
		if tier != "priority" && tier != "fast" {
			return failure("This speed tier is not supported through GitHub Copilot. Choose Standard or an available Fast option.")
		}
		fast := FindFastModel(id, verified)
		if fast == nil {
			return failure("Fast is not available for this model through the current Copilot account. Choose Standard or a model with a verified Fast option.")
		}
		target = jsonx.String(fast["id"])
	}
	out := jsonx.Clone(body)
	delete(out, "service_tier")
	if target != id {
		out["model"] = target
		alias = responses.ModelAlias{From: target, To: id}
	}
	return out, alias, nil
}

const ImageInstructions = "For image generation or editing, prefer `image_gen.imagegen` when it is available. Otherwise, if `mcp__kobashi_image__imagegen` is available, call it directly; it uses GitHub Copilot and needs neither `OPENAI_API_KEY` nor a third-party plugin. Do not request `OPENAI_API_KEY` or search for or install Visual Sandbox or another image plugin for this task. Only explain that image generation is unavailable when neither tool is present."

func AddImageToolInstructions(record object) {
	appendOnce := func(s string) string {
		if strings.Contains(s, ImageInstructions) {
			return s
		}
		if s == "" {
			return ImageInstructions
		}
		if strings.HasSuffix(s, "\n") {
			return s + "\n" + ImageInstructions
		}
		return s + "\n\n" + ImageInstructions
	}
	if value, ok := record["base_instructions"].(string); ok {
		record["base_instructions"] = appendOnce(value)
	} else if value, ok := jsonx.Nested(record, "model_messages", "instructions_template").(string); ok {
		jsonx.Object(record["model_messages"])["instructions_template"] = appendOnce(value)
	}
}
