package bridge

import (
	"errors"
	"fmt"
	"strings"
	"time"

	wbmodel "github.com/wxbbb42/Copilot-Proxy-App/internal/providers/workbuddy"
)

func workbuddyResponseID(chatID string) string {
	chatID = strings.TrimSpace(chatID)
	if strings.HasPrefix(chatID, "resp_") {
		return chatID
	}
	if chatID == "" {
		chatID = fmt.Sprintf("chat_%d", time.Now().UnixNano())
	}
	var safe strings.Builder
	for _, r := range chatID {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			safe.WriteRune(r)
		}
	}
	if safe.Len() == 0 {
		safe.WriteString("chat")
	}
	return "resp_" + safe.String()
}

func workbuddyChatUsage(usage object) object {
	input := int64(number(usage["prompt_tokens"]))
	if input == 0 {
		input = int64(number(usage["input_tokens"]))
	}
	output := int64(number(usage["completion_tokens"]))
	if output == 0 {
		output = int64(number(usage["output_tokens"]))
	}
	cached := int64(number(nested(usage, "prompt_tokens_details", "cached_tokens")))
	if cached == 0 {
		cached = int64(number(nested(usage, "input_tokens_details", "cached_tokens")))
	}
	reasoning := int64(number(nested(usage, "completion_tokens_details", "reasoning_tokens")))
	if reasoning == 0 {
		reasoning = int64(number(nested(usage, "output_tokens_details", "reasoning_tokens")))
	}
	total := int64(number(usage["total_tokens"]))
	if total == 0 {
		total = input + output
	}
	return object{
		"input_tokens": input, "input_tokens_details": object{"cached_tokens": cached},
		"output_tokens": output, "output_tokens_details": object{"reasoning_tokens": reasoning},
		"total_tokens": total,
	}
}

func workbuddyResponseStatus(finish string) (string, string) {
	switch finish {
	case "length":
		return "incomplete", "max_output_tokens"
	case "content_filter":
		return "incomplete", "content_filter"
	default:
		return "completed", ""
	}
}

func workbuddyChatOutput(message object, responseID string, plan *workbuddyChatPlan) ([]any, map[string]string, string, error) {
	output := []any{}
	signatures := map[string]string{}
	opaque := str(message["reasoning_opaque"])
	reasoning := chatReasoning(message)
	if reasoning != "" {
		output = append(output, object{"id": "rs_" + responseID + "_0", "type": "reasoning", "summary": []any{object{"type": "summary_text", "text": reasoning}}})
	}
	content := []any{}
	if text := str(message["content"]); text != "" {
		content = append(content, object{"type": "output_text", "text": text, "annotations": []any{}})
	} else {
		for _, raw := range arr(message["content"]) {
			part := obj(raw)
			if text := str(part["text"]); text != "" && (part["type"] == "text" || part["type"] == "output_text") {
				content = append(content, object{"type": "output_text", "text": text, "annotations": []any{}})
			}
		}
	}
	if len(content) > 0 {
		output = append(output, object{"id": "msg_" + responseID, "type": "message", "status": "completed", "role": "assistant", "phase": "final_answer", "content": content})
	}
	for index, raw := range arr(message["tool_calls"]) {
		call := obj(raw)
		callID := str(call["id"])
		name := str(nested(call, "function", "name"))
		if callID == "" || name == "" {
			return nil, nil, "", errors.New("Copilot Chat returned a tool call without ID or name")
		}
		arguments := str(nested(call, "function", "arguments"))
		if arguments == "" {
			arguments = "{}"
		}
		signature := str(nested(call, "extra_content", "google", "thought_signature"))
		if signature != "" {
			signatures[callID] = signature
		}
		item := object{"id": fmt.Sprintf("fc_%s_%d", callID, index), "type": "function_call", "status": "completed", "call_id": callID, "name": plan.names.Original(name), "arguments": arguments}
		if signature != "" {
			item["extra_content"] = object{"google": object{"thought_signature": signature}}
		}
		output = append(output, item)
		plan.history.record(plan.scope, callID, workbuddyCachedCall{Name: name, Arguments: arguments, Signature: signature, Opaque: opaque})
	}
	envelope := encodeWorkBuddyChatEnvelope(str(plan.route.Model["id"]), opaque, signatures)
	if envelope != "" {
		if len(output) > 0 && obj(output[0])["type"] == "reasoning" {
			obj(output[0])["encrypted_content"] = envelope
		} else {
			output = append([]any{object{"id": "rs_" + responseID + "_0", "type": "reasoning", "summary": []any{}, "encrypted_content": envelope}}, output...)
		}
	}
	return output, signatures, opaque, nil
}

func (a *App) workbuddyChatResponse(body object, plan *workbuddyChatPlan) (object, error) {
	choices := arr(body["choices"])
	if len(choices) == 0 {
		return nil, errors.New("Copilot Chat returned no choices")
	}
	choice, message := obj(choices[0]), obj(nested(choices[0], "message"))
	if message == nil {
		return nil, errors.New("Copilot Chat returned no assistant message")
	}
	responseID := workbuddyResponseID(str(body["id"]))
	output, _, _, err := workbuddyChatOutput(message, responseID, plan)
	if err != nil {
		return nil, err
	}
	finish := str(choice["finish_reason"])
	if finish == "" {
		return nil, errors.New("Copilot Chat response did not complete")
	}
	status, incomplete := workbuddyResponseStatus(finish)
	response := object{"id": responseID, "object": "response", "created_at": int64(number(body["created"])), "status": status, "model": wbmodel.RouteClientID(plan.route), "output": output, "usage": workbuddyChatUsage(obj(body["usage"]))}
	if incomplete != "" {
		response["incomplete_details"] = object{"reason": incomplete}
	}
	return response, nil
}
