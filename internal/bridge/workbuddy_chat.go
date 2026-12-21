package bridge

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	toolwire "github.com/wxbbb42/Copilot-Proxy-App/internal/protocol/tools"
	wbmodel "github.com/wxbbb42/Copilot-Proxy-App/internal/providers/workbuddy"
)

// The Responses <-> Chat lifecycle implemented here is adapted from CC Switch's
// MIT-licensed transform_codex_chat.rs, streaming_codex_chat.rs and
// codex_chat_history.rs at commit 4dc4bdc636a186b5ff8287674cea2f28a78162ae.
// It is deliberately scoped to WorkBuddy's Responses facade for Copilot models
// that only expose Chat Completions. WorkBuddy remains the harness.

const workbuddyChatEnvelopeVersion = "wbchat1"
const workbuddyChatHistoryLimit = 512
const workbuddyChatHistoryValueLimit = 1 << 20
const workbuddyChatHistoryBytesLimit = 16 << 20

type workbuddyChatScope struct {
	generation uint64
	epoch      <-chan struct{}
}

type workbuddyCachedCall struct {
	Name, Arguments, Signature, Opaque string
	Ambiguous                          bool
}

type workbuddyChatHistory struct {
	mu    sync.Mutex
	scope workbuddyChatScope
	calls map[string]workbuddyCachedCall
	order []string
	bytes int
}

type workbuddyChatEnvelope struct {
	Version    string            `json:"kobashi"`
	Model      string            `json:"model"`
	Opaque     string            `json:"opaque,omitempty"`
	Signatures map[string]string `json:"signatures,omitempty"`
}

type workbuddyChatPlan struct {
	app       *App
	route     wbmodel.Model
	names     toolwire.Names
	scope     workbuddyChatScope
	history   *workbuddyChatHistory
	recovered map[string]string
}

func workbuddyInstructionText(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	texts := []string{}
	for _, part := range arr(value) {
		if text := str(obj(part)["text"]); text != "" {
			texts = append(texts, text)
		}
	}
	return strings.Join(texts, "\n\n")
}

func workbuddyResponseContent(content any) (any, error) {
	if text, ok := content.(string); ok {
		return text, nil
	}
	parts := []any{}
	allText := true
	for _, raw := range arr(content) {
		part := obj(raw)
		switch str(part["type"]) {
		case "input_text", "output_text", "text":
			parts = append(parts, object{"type": "text", "text": str(part["text"])})
		case "input_image", "image_url":
			address := str(part["image_url"])
			if address == "" {
				address = str(nested(part, "image_url", "url"))
			}
			if address == "" {
				return nil, errors.New("WorkBuddy image input has no URL")
			}
			parts = append(parts, object{"type": "image_url", "image_url": object{"url": address}})
			allText = false
		case "refusal":
			parts = append(parts, object{"type": "text", "text": str(part["refusal"])})
		default:
			return nil, fmt.Errorf("Unsupported WorkBuddy Responses content type %q", str(part["type"]))
		}
	}
	if allText {
		texts := []string{}
		for _, raw := range parts {
			texts = append(texts, str(obj(raw)["text"]))
		}
		return strings.Join(texts, "\n"), nil
	}
	return parts, nil
}

func workbuddyToolOutput(output any) (string, []any, error) {
	if text, ok := output.(string); ok {
		return text, nil, nil
	}
	if obj(output) != nil {
		return string(jsonBytes(output)), nil, nil
	}
	texts, media := []string{}, []any{}
	for _, raw := range arr(output) {
		part := obj(raw)
		switch str(part["type"]) {
		case "input_text", "output_text", "text":
			texts = append(texts, str(part["text"]))
		case "input_image", "image_url":
			address := str(part["image_url"])
			if address == "" {
				address = str(nested(part, "image_url", "url"))
			}
			if address == "" {
				return "", nil, errors.New("WorkBuddy tool image has no URL")
			}
			media = append(media, object{"type": "image_url", "image_url": object{"url": address}})
		default:
			texts = append(texts, string(jsonBytes(part)))
		}
	}
	return strings.Join(texts, "\n"), media, nil
}

func workbuddyChatTool(tool object) (object, error) {
	if tool["type"] != "function" || str(tool["name"]) == "" {
		return nil, errors.New("WorkBuddy Chat facade supports function tools only")
	}
	fn := object{"name": tool["name"], "parameters": tool["parameters"]}
	if fn["parameters"] == nil {
		fn["parameters"] = object{"type": "object", "properties": object{}}
	}
	if description := str(tool["description"]); description != "" {
		fn["description"] = description
	}
	if strict, ok := tool["strict"].(bool); ok {
		fn["strict"] = strict
	}
	return object{"type": "function", "function": fn}, nil
}

func workbuddyGeminiSchema(value any) any {
	switch value := value.(type) {
	case object:
		out := object{}
		for key, child := range value {
			out[key] = child
		}
		delete(out, "encrypted")
		if values := arr(out["enum"]); values != nil {
			nonString := false
			stringsOnly := []any{}
			for _, item := range values {
				if _, ok := item.(string); ok {
					stringsOnly = append(stringsOnly, item)
				} else {
					nonString = true
				}
			}
			if nonString {
				if out["type"] == "string" && len(stringsOnly) > 0 {
					out["enum"] = stringsOnly
				} else {
					delete(out, "enum")
					allowed := []string{}
					for _, item := range values {
						allowed = append(allowed, string(jsonBytes(item)))
					}
					hint := "Allowed values: " + strings.Join(allowed, ", ")
					if existing := strings.TrimSpace(str(out["description"])); existing != "" {
						out["description"] = existing + "\n" + hint
					} else {
						out["description"] = hint
					}
				}
			}
		}
		for _, key := range []string{"properties", "patternProperties", "$defs", "definitions", "dependentSchemas", "dependencies"} {
			if children := obj(out[key]); children != nil {
				for name, child := range children {
					children[name] = workbuddyGeminiSchema(child)
				}
			}
		}
		for _, key := range []string{"items", "additionalItems", "contains", "propertyNames", "additionalProperties", "unevaluatedItems", "unevaluatedProperties", "contentSchema", "not", "if", "then", "else"} {
			if child, ok := out[key]; ok {
				out[key] = workbuddyGeminiSchema(child)
			}
		}
		for _, key := range []string{"prefixItems", "allOf", "anyOf", "oneOf"} {
			if children := arr(out[key]); children != nil {
				for i, child := range children {
					children[i] = workbuddyGeminiSchema(child)
				}
			}
		}
		return out
	case []any:
		out := make([]any, len(value))
		for i, child := range value {
			out[i] = workbuddyGeminiSchema(child)
		}
		return out
	default:
		return value
	}
}

func workbuddyChatToolChoice(value any) any {
	choice := obj(value)
	if choice["type"] == "function" && str(choice["name"]) != "" {
		return object{"type": "function", "function": object{"name": choice["name"]}}
	}
	return value
}

func (a *App) workbuddyChatRequest(body object, route wbmodel.Model, names toolwire.Names) (object, *workbuddyChatPlan, error) {
	history, scope := a.chatHistory()
	plan := &workbuddyChatPlan{app: a, route: route, names: names, scope: scope, history: history, recovered: map[string]string{}}
	model := str(route.Model["id"])
	if model == "" {
		model = route.ID
	}
	for _, raw := range arr(body["input"]) {
		item := obj(raw)
		if item["type"] != "reasoning" {
			continue
		}
		if envelope, ok := decodeWorkBuddyChatEnvelope(str(item["encrypted_content"]), model); ok {
			for id, signature := range envelope.Signatures {
				if id != "" && signature != "" {
					plan.recovered[id] = signature
				}
			}
		}
	}
	messages := []any{}
	if instructions := workbuddyInstructionText(body["instructions"]); instructions != "" {
		messages = append(messages, object{"role": "system", "content": instructions})
	}
	known := map[string]bool{}
	pendingReasoning, pendingOpaque := "", ""
	lastAssistant := -1
	attachPending := func(message object) {
		if pendingReasoning != "" {
			message["reasoning_content"] = pendingReasoning
			pendingReasoning = ""
		}
		if pendingOpaque != "" {
			message["reasoning_opaque"] = pendingOpaque
			pendingOpaque = ""
		}
	}
	ensureAssistant := func() object {
		if lastAssistant >= 0 && lastAssistant == len(messages)-1 {
			return obj(messages[lastAssistant])
		}
		message := object{"role": "assistant", "content": nil}
		attachPending(message)
		messages = append(messages, message)
		lastAssistant = len(messages) - 1
		return message
	}
	appendBoundary := func(message object) {
		if pendingReasoning != "" || pendingOpaque != "" {
			if lastAssistant >= 0 {
				attachPending(obj(messages[lastAssistant]))
			}
		}
		messages = append(messages, message)
		if message["role"] == "assistant" {
			lastAssistant = len(messages) - 1
		} else {
			lastAssistant = -1
		}
	}
	input := body["input"]
	if text, ok := input.(string); ok {
		messages = append(messages, object{"role": "user", "content": text})
	} else {
		for _, raw := range arr(input) {
			if text, ok := raw.(string); ok {
				appendBoundary(object{"role": "user", "content": text})
				continue
			}
			item := obj(raw)
			typ := str(item["type"])
			// The public Responses API accepts input message shorthand with
			// role/content and no explicit type. WorkBuddy uses this shape in
			// real Desktop conversations; native Responses upstreams accept it,
			// so the Chat façade must normalize it rather than report type "".
			if typ == "" {
				role := str(item["role"])
				content, hasContent := item["content"]
				_, stringContent := content.(string)
				arrayContent := arr(content) != nil
				if contains([]string{"system", "developer", "user", "assistant"}, role) && hasContent && (stringContent || arrayContent) {
					typ = "message"
				}
			}
			switch typ {
			case "message":
				role := str(item["role"])
				if role == "developer" {
					role = "system"
				}
				if !contains([]string{"system", "user", "assistant"}, role) {
					return nil, nil, fmt.Errorf("Unsupported WorkBuddy Responses role %q", role)
				}
				content, err := workbuddyResponseContent(item["content"])
				if err != nil {
					return nil, nil, err
				}
				message := object{"role": role, "content": content}
				if role == "assistant" {
					attachPending(message)
				}
				appendBoundary(message)
			case "input_text", "input_image":
				content, err := workbuddyResponseContent([]any{item})
				if err != nil {
					return nil, nil, err
				}
				appendBoundary(object{"role": "user", "content": content})
			case "reasoning":
				if text := reasoningText(item); text != "" {
					if pendingReasoning != "" {
						pendingReasoning += "\n"
					}
					pendingReasoning += text
				}
				if envelope, ok := decodeWorkBuddyChatEnvelope(str(item["encrypted_content"]), model); ok {
					pendingOpaque = envelope.Opaque
				}
			case "function_call":
				callID, name := str(item["call_id"]), str(item["name"])
				if callID == "" || name == "" {
					return nil, nil, errors.New("WorkBuddy function call is missing call_id or name")
				}
				arguments := str(item["arguments"])
				if arguments == "" {
					arguments = "{}"
				}
				signature := str(nested(item, "extra_content", "google", "thought_signature"))
				if signature == "" {
					signature = plan.recovered[callID]
				}
				if signature == "" {
					cached, ok, err := history.lookup(scope, callID)
					if err != nil {
						return nil, nil, err
					}
					if ok {
						signature = cached.Signature
						if pendingOpaque == "" {
							pendingOpaque = cached.Opaque
						}
					}
				}
				call := object{"id": callID, "type": "function", "function": object{"name": name, "arguments": arguments}}
				if signature != "" {
					call["extra_content"] = object{"google": object{"thought_signature": signature}}
				}
				assistant := ensureAssistant()
				assistant["tool_calls"] = append(arr(assistant["tool_calls"]), call)
				known[callID] = true
			case "function_call_output":
				callID := str(item["call_id"])
				if callID == "" {
					return nil, nil, errors.New("WorkBuddy function result is missing call_id")
				}
				if !known[callID] {
					cached, ok, err := history.lookup(scope, callID)
					if err != nil {
						return nil, nil, err
					}
					if ok {
						call := object{"id": callID, "type": "function", "function": object{"name": cached.Name, "arguments": cached.Arguments}}
						if cached.Signature != "" {
							call["extra_content"] = object{"google": object{"thought_signature": cached.Signature}}
						}
						assistant := object{"role": "assistant", "content": nil, "tool_calls": []any{call}}
						if cached.Opaque != "" {
							assistant["reasoning_opaque"] = cached.Opaque
						}
						messages = append(messages, assistant)
						known[callID] = true
						lastAssistant = len(messages) - 1
					}
				}
				if !known[callID] {
					return nil, nil, fmt.Errorf("WorkBuddy function result %q has no matching call", callID)
				}
				content, media, err := workbuddyToolOutput(item["output"])
				if err != nil {
					return nil, nil, err
				}
				messages = append(messages, object{"role": "tool", "tool_call_id": callID, "content": content})
				lastAssistant = -1
				if len(media) > 0 {
					parts := []any{object{"type": "text", "text": "Tool result image for " + callID + "."}}
					parts = append(parts, media...)
					messages = append(messages, object{"role": "user", "content": parts})
				}
			default:
				return nil, nil, fmt.Errorf("Unsupported WorkBuddy Responses input type %q", typ)
			}
		}
	}
	if pendingReasoning != "" || pendingOpaque != "" {
		if lastAssistant >= 0 {
			attachPending(obj(messages[lastAssistant]))
		}
	}
	payload := object{"model": model, "messages": messages, "stream": body["stream"] == true}
	if payload["stream"] == true {
		payload["stream_options"] = object{"include_usage": true}
	}
	if budget := body["max_output_tokens"]; budget != nil {
		payload["max_tokens"] = budget
	}
	if effort := str(nested(body, "reasoning", "effort")); effort != "" {
		payload["reasoning_effort"] = effort
	}
	for _, key := range []string{"temperature", "top_p", "stop", "seed", "parallel_tool_calls", "response_format"} {
		if value, ok := body[key]; ok {
			payload[key] = value
		}
	}
	tools := []any{}
	for _, raw := range arr(body["tools"]) {
		tool, err := workbuddyChatTool(obj(raw))
		if err != nil {
			return nil, nil, err
		}
		tools = append(tools, tool)
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimPrefix(model, "google/")), "gemini-") {
		for _, raw := range tools {
			fn := obj(obj(raw)["function"])
			fn["parameters"] = workbuddyGeminiSchema(fn["parameters"])
		}
	}
	if len(tools) > 0 {
		payload["tools"] = tools
		if choice := body["tool_choice"]; choice != nil {
			payload["tool_choice"] = workbuddyChatToolChoice(choice)
		}
	} else {
		delete(payload, "parallel_tool_calls")
	}
	return payload, plan, nil
}
