package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	catalog "github.com/wxbbb42/Copilot-Proxy-App/internal/models"
	codexmodel "github.com/wxbbb42/Copilot-Proxy-App/internal/providers/codex"
)

func loadNativeCatalog(ctx context.Context, home string) ([]object, error) {
	scratch, err := os.MkdirTemp("", "bifrost-codex-catalog-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(scratch)
	commands := append(codexCommands(home), "codex")
	commands = append(commands, filepath.Join(home, ".local", "bin", "codex"), filepath.Join(home, ".npm-global", "bin", "codex"))
	var last error
	for _, command := range commands {
		if strings.ContainsAny(command, `\/`) {
			if _, err := os.Stat(command); err != nil {
				continue
			}
		}
		bounded, cancel := context.WithTimeout(ctx, 5*time.Second)
		cmd := exec.CommandContext(bounded, command, "debug", "models", "--bundled")
		cmd.Env = replaceEnv(os.Environ(), "CODEX_HOME", scratch)
		hideCommand(cmd)
		out, e := cmd.Output()
		cancel()
		if e != nil {
			last = e
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			continue
		}
		var catalog struct {
			Models []object `json:"models"`
		}
		if json.Unmarshal(out, &catalog) == nil && catalog.Models != nil {
			return catalog.Models, nil
		}
		last = errors.New("native Codex catalog is invalid")
	}
	if last == nil {
		last = errors.New("Codex executable not found")
	}
	return nil, last
}
func replaceEnv(env []string, key, value string) []string {
	out := []string{}
	for _, s := range env {
		if !strings.HasPrefix(strings.ToUpper(s), strings.ToUpper(key)+"=") {
			out = append(out, s)
		}
	}
	return append(out, key+"="+value)
}
func nativeHasUltra(n object) bool {
	for _, level := range arr(n["supported_reasoning_levels"]) {
		if obj(level)["effort"] == "ultra" {
			return true
		}
	}
	return false
}
func fallbackModel(id, name string, priority int) object {
	return object{"slug": id, "display_name": name, "description": name + " (available through GitHub Copilot).", "default_reasoning_level": nil, "supported_reasoning_levels": []any{},
		"shell_type": "unified_exec", "visibility": "list", "supported_in_api": true, "priority": priority, "additional_speed_tiers": []any{}, "service_tiers": []any{},
		"availability_nux": nil, "upgrade": nil, "include_skills_usage_instructions": true, "include_plugin_usage_instructions": true, "include_apps_usage_instructions": true,
		"default_reasoning_summary": "auto", "support_verbosity": true, "apply_patch_tool_type": "freeform", "web_search_tool_type": "text_and_image",
		"truncation_policy": object{"mode": "tokens", "limit": 10000}, "supports_image_detail_original": true, "context_window": 272000, "max_context_window": 272000,
		"effective_context_window_percent": 95, "experimental_supported_tools": []any{}, "input_modalities": []any{"text", "image"}, "supports_search_tool": true, "use_responses_lite": true,
		"base_instructions": "You are Codex, an agentic coding assistant. Follow developer and user instructions, use the available tools when helpful, and work carefully in the user's workspace."}
}
func usableNative(n object) bool {
	_, api := n["supported_in_api"].(bool)
	_, verbosity := n["support_verbosity"].(bool)
	_, instructions := n["base_instructions"].(string)
	_, instructionTemplate := nested(n, "model_messages", "instructions_template").(string)
	_, priority := n["priority"].(float64)
	if _, integer := n["priority"].(int); integer {
		priority = true
	}
	return str(n["slug"]) != "" && str(n["display_name"]) != "" && arr(n["supported_reasoning_levels"]) != nil &&
		str(n["shell_type"]) != "" && str(n["visibility"]) != "" && api && priority &&
		verbosity && obj(n["truncation_policy"]) != nil && arr(n["experimental_supported_tools"]) != nil &&
		(instructions || instructionTemplate)
}
func buildCatalog(bundled, models []object) object {
	out := []any{}
	live := codexmodel.SelectModels(models)
	picker := []object{}
	for _, model := range live {
		if catalog.FastBaseID(str(model["id"])) == "" {
			picker = append(picker, model)
		}
	}
	for i, model := range picker {
		id := str(model["id"])
		name := str(model["name"])
		if name == "" {
			name = id
		}
		verified := obj(model[codexmodel.VerifiedField])
		template := obj(verified["native"])
		exact := template != nil
		if _, has := verified["native"]; !has {
			for _, n := range bundled {
				if n["slug"] == id && usableNative(n) {
					template = n
					exact = true
					break
				}
			}
		}
		if template == nil {
			candidates := []object{}
			for _, n := range bundled {
				if n["slug"] != id && usableNative(n) {
					candidates = append(candidates, n)
				}
			}
			small := func(s string) bool { return strings.Contains(s, "mini") || strings.Contains(s, "luna") }
			sort.SliceStable(candidates, func(a, b int) bool {
				left, right := str(candidates[a]["slug"]), str(candidates[b]["slug"])
				if (small(left) == small(id)) != (small(right) == small(id)) {
					return small(left) == small(id)
				}
				distance := func(s string) int {
					x, y := catalog.ModelVersion(s), catalog.ModelVersion(id)
					return abs(x[1]-y[1])*1000 + abs(x[2]-y[2])*10 + abs(x[3]-y[3])
				}
				if distance(left) != distance(right) {
					return distance(left) < distance(right)
				}
				return catalog.Less(left, right)
			})
			if len(candidates) > 0 {
				template = candidates[0]
			}
		}
		record := fallbackModel(id, name, i+1)
		if template != nil {
			record = clone(template)
		}
		record["slug"] = id
		record["visibility"] = "list"
		record["supported_in_api"] = true
		record["priority"] = i + 1
		record["service_tiers"] = []any{}
		record["additional_speed_tiers"] = []any{}
		delete(record, "default_service_tier")
		if fast := codexmodel.FindFastModel(id, live); fast != nil && fast["id"] != id && verified != nil && obj(fast[codexmodel.VerifiedField]) != nil {
			record["additional_speed_tiers"] = []any{"fast"}
			record["service_tiers"] = []any{object{"id": "priority", "name": "Fast", "description": "Fast responses through GitHub Copilot"}}
		}
		record["availability_nux"] = nil
		record["upgrade"] = nil
		if !exact {
			record["display_name"] = name
			record["description"] = name + " (available through GitHub Copilot)."
		}
		available := catalog.Efforts(model)
		underlying := str(template["multi_agent_reasoning_effort"])
		if underlying == "" {
			underlying = "max"
		}
		if exact && nativeHasUltra(template) && contains(available, underlying) {
			available = append(available, "ultra")
		}
		levels := []any{}
		for _, effort := range available {
			description := map[string]string{"none": "No reasoning", "minimal": "Fastest responses with minimal reasoning", "low": "Fast responses with lighter reasoning", "medium": "Balances speed and reasoning depth for everyday tasks", "high": "Greater reasoning depth for complex problems", "xhigh": "Extra high reasoning depth for complex problems", "max": "Maximum reasoning depth for the hardest problems", "ultra": "Maximum reasoning with automatic task delegation"}[effort]
			for _, level := range arr(template["supported_reasoning_levels"]) {
				if obj(level)["effort"] == effort && str(obj(level)["description"]) != "" {
					description = str(obj(level)["description"])
					break
				}
			}
			levels = append(levels, object{"effort": effort, "description": description})
		}
		record["supported_reasoning_levels"] = levels
		record["default_reasoning_level"] = nil
		if preferred := str(template["default_reasoning_level"]); contains(available, preferred) {
			record["default_reasoning_level"] = preferred
		} else {
			for _, e := range []string{"medium", "low", "high", "minimal", "none", "xhigh", "max", "ultra"} {
				if contains(available, e) {
					record["default_reasoning_level"] = e
					break
				}
			}
		}
		contextWindow := number(template["context_window"])
		if contextWindow <= 0 {
			contextWindow = 272000
		}
		compact := number(template["auto_compact_token_limit"])
		maxContext, maxPrompt := number(nested(model, "capabilities", "limits", "max_context_window_tokens")), number(nested(model, "capabilities", "limits", "max_prompt_tokens"))
		if maxContext >= 1000000 {
			contextWindow = 1000000
			compact = 900000
			if maxPrompt > 0 && maxPrompt < compact {
				compact = maxPrompt
			}
		} else if maxPrompt > 0 || maxContext > 0 {
			contextWindow = maxPrompt
			if contextWindow <= 0 {
				contextWindow = maxContext
			}
			compact = 0
		}
		record["context_window"] = int(contextWindow)
		record["max_context_window"] = int(contextWindow)
		if compact > 0 {
			record["auto_compact_token_limit"] = int(compact)
		} else {
			delete(record, "auto_compact_token_limit")
		}
		rules, ok := verified["constraints"].(constraints)
		if !ok && obj(verified["constraints"]) != nil {
			rules = constraints{}
			for key, value := range obj(verified["constraints"]) {
				if value == nil {
					rules[key] = nil
				} else {
					rules[key] = stringsOf(value)
				}
			}
			ok = true
		}
		if ok {
			if v, has := rules["text.verbosity"]; has && v == nil {
				record["support_verbosity"] = false
			}
			if v, has := rules["reasoning.summary"]; has {
				if v == nil {
					record["default_reasoning_summary"] = "none"
				} else if !contains(v, str(record["default_reasoning_summary"])) && len(v) > 0 {
					record["default_reasoning_summary"] = v[0]
					if contains(v, "auto") {
						record["default_reasoning_summary"] = "auto"
					}
				}
			}
		}
		codexmodel.AddImageToolInstructions(record)
		out = append(out, record)
	}
	return object{"models": out}
}
func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
