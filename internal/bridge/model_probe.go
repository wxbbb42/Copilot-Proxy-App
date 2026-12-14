package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/wxbbb42/Copilot-Proxy-App/internal/copilot"
	catalog "github.com/wxbbb42/Copilot-Proxy-App/internal/models"
	"github.com/wxbbb42/Copilot-Proxy-App/internal/protocol/sse"
)

func probeRequest(entry modelEntry) object {
	available := catalog.Efforts(entry.Model)
	native := entry.ProbeNative
	if native == nil {
		native = entry.Native
	}
	effort := ""
	if nativeHasUltra(native) {
		underlying := str(native["multi_agent_reasoning_effort"])
		if underlying == "" {
			underlying = "max"
		}
		if contains(available, underlying) {
			effort = underlying
		}
	}
	if effort == "" {
		for _, s := range []string{"low", "minimal", "none", "medium", "high", "xhigh", "max"} {
			if contains(available, s) {
				effort = s
				break
			}
		}
	}
	reasoning := object{"context": "all_turns"}
	if effort != "" {
		reasoning["effort"] = effort
	}
	out := object{"model": entry.Model["id"], "input": []any{object{"role": "user", "content": "Call " + probeTool + " with value OK. Do nothing else."}},
		"tools":       []any{object{"type": "function", "name": probeTool, "description": "Return the capability check result.", "parameters": object{"type": "object", "properties": object{"value": object{"type": "string", "enum": []any{"OK"}}}, "required": []any{"value"}, "additionalProperties": false}, "strict": true}},
		"tool_choice": object{"type": "function", "name": probeTool}, "parallel_tool_calls": true, "reasoning": reasoning,
		"include": []any{"reasoning.encrypted_content"}, "store": false, "stream": true, "max_output_tokens": 1024}
	if native["support_verbosity"] != false {
		out["text"] = object{"verbosity": "low"}
	}
	return out
}
func (a *App) probe(ctx context.Context, entry modelEntry) modelRecord {
	body := probeRequest(entry)
	result := modelRecord{State: "transient", Constraints: constraints{}, Reason: "network_or_timeout"}
	authRetried := false
	for attempt := 0; attempt < 4; attempt++ {
		bounded, cancel := context.WithTimeout(ctx, 45*time.Second)
		response, err := a.copilotWithRetry(bounded, "POST", "/v1/responses", jsonBytes(body), &authRetried)
		var data []byte
		if err == nil {
			data, err = copilot.ReadResponse(response, 512<<10)
		}
		cancel()
		if err != nil {
			log.Printf("Capability check %s: %v", str(entry.Model["id"]), err)
			return result
		}
		status := response.StatusCode
		completed, tool := false, false
		var errorBody object
		if status == 200 && strings.Contains(strings.ToLower(response.Header.Get("Content-Type")), "text/event-stream") {
			inspect := func(item object) {
				if item["type"] == "function_call" && item["name"] == probeTool {
					var input object
					if json.Unmarshal([]byte(str(item["arguments"])), &input) == nil && input["value"] == "OK" {
						tool = true
					}
				}
			}
			err = sse.Read(bytes.NewReader(data), func(e sse.Event) error {
				v, name := e.Data()
				if v == nil {
					return nil
				}
				typ := str(v["type"])
				if typ == "" {
					typ = name
				}
				if typ == "response.output_item.done" {
					inspect(obj(v["item"]))
				}
				if typ == "response.completed" {
					completed = nested(v, "response", "status") == "completed"
					for _, item := range arr(nested(v, "response", "output")) {
						inspect(obj(item))
					}
				}
				if parseError(v) != nil {
					errorBody = v
				}
				if typ == "error" && errorBody == nil {
					errorBody = object{"error": v}
				}
				if typ == "response.failed" && errorBody == nil {
					errorBody = object{"error": object{}}
				}
				return nil
			})
		} else {
			_ = json.Unmarshal(data, &errorBody)
			if status == 200 {
				result.State = "unavailable"
				result.Reason = "streaming_not_observed"
				return result
			}
		}
		if status == 200 && completed && tool && errorBody == nil && err == nil {
			result.State = "verified"
			result.Reason = nil
			result.CheckedEffort = nested(body, "reasoning", "effort")
			return result
		}
		if (status == 400 || (status == 200 && errorBody != nil)) && attempt < 3 {
			next, rules, changed := repairRequest(body, errorBody)
			if changed {
				for k, v := range rules {
					result.Constraints[k] = v
				}
				body = next
				continue
			}
		}
		code := str(parseError(errorBody)["code"])
		transient := slices.Contains([]int{401, 408, 429}, status) || status >= 500 || contains([]string{"server_error", "rate_limit_exceeded", "overloaded", "insufficient_quota", "timeout"}, code) ||
			(status == 200 && !completed && errorBody == nil)
		result.Reason = code
		if code == "" {
			result.Reason = "probe_rejected"
		}
		if !transient {
			result.State = "unavailable"
		}
		return result
	}
	return result
}
