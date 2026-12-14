package bridge

import (
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/wxbbb42/Copilot-Proxy-App/internal/protocol/sse"
	wbmodel "github.com/wxbbb42/Copilot-Proxy-App/internal/providers/workbuddy"
)

type workbuddyChatToolState struct {
	Index                       int
	ID, ItemID, Name, Signature string
	Arguments                   strings.Builder
	Added                       bool
}

type workbuddyIndexedOutput struct {
	index int
	item  object
}

type workbuddyChatStreamState struct {
	plan                       *workbuddyChatPlan
	responseID, model, opaque  string
	created                    int64
	started, doneMarker        bool
	finish                     string
	reasoningID, reasoningText string
	reasoningIndex             int
	reasoningAdded             bool
	messageID, text            string
	messageIndex               int
	messageAdded               bool
	nextIndex                  int
	tools                      map[int]*workbuddyChatToolState
	usage                      object
	output                     []workbuddyIndexedOutput
}

func newWorkBuddyChatStreamState(plan *workbuddyChatPlan) *workbuddyChatStreamState {
	return &workbuddyChatStreamState{plan: plan, responseID: "resp_workbuddy", model: wbmodel.RouteClientID(plan.route), tools: map[int]*workbuddyChatToolState{}, reasoningIndex: -1, messageIndex: -1}
}

func (s *workbuddyChatStreamState) base(status string, output []any) object {
	return object{"id": s.responseID, "object": "response", "created_at": s.created, "status": status, "model": s.model, "output": output, "usage": s.usage}
}

func (s *workbuddyChatStreamState) completedOutput() []any {
	values := append([]workbuddyIndexedOutput{}, s.output...)
	sort.SliceStable(values, func(i, j int) bool { return values[i].index < values[j].index })
	out := make([]any, len(values))
	for i, value := range values {
		out[i] = value.item
	}
	return out
}

func writeWorkBuddyResponseEvent(w io.Writer, typ string, body object) error {
	body["type"] = typ
	_, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", typ, jsonBytes(body))
	if err == nil {
		if flusher, ok := w.(interface{ Flush() }); ok {
			flusher.Flush()
		}
	}
	return err
}

func (s *workbuddyChatStreamState) start(w io.Writer) error {
	if s.started {
		return nil
	}
	s.started = true
	response := s.base("in_progress", []any{})
	if err := writeWorkBuddyResponseEvent(w, "response.created", object{"response": response}); err != nil {
		return err
	}
	return writeWorkBuddyResponseEvent(w, "response.in_progress", object{"response": response})
}

func (s *workbuddyChatStreamState) reasoningDelta(w io.Writer, delta string) error {
	if delta == "" {
		return nil
	}
	if !s.reasoningAdded {
		s.reasoningAdded = true
		s.reasoningIndex = s.nextIndex
		s.nextIndex++
		s.reasoningID = fmt.Sprintf("rs_%s_%d", s.responseID, s.reasoningIndex)
		item := object{"id": s.reasoningID, "type": "reasoning", "summary": []any{}}
		if err := writeWorkBuddyResponseEvent(w, "response.output_item.added", object{"response_id": s.responseID, "output_index": s.reasoningIndex, "item": item}); err != nil {
			return err
		}
		if err := writeWorkBuddyResponseEvent(w, "response.reasoning_summary_part.added", object{"response_id": s.responseID, "output_index": s.reasoningIndex, "item_id": s.reasoningID, "summary_index": 0, "part": object{"type": "summary_text", "text": ""}}); err != nil {
			return err
		}
	}
	s.reasoningText += delta
	return writeWorkBuddyResponseEvent(w, "response.reasoning_summary_text.delta", object{"response_id": s.responseID, "output_index": s.reasoningIndex, "item_id": s.reasoningID, "summary_index": 0, "delta": delta})
}

func (s *workbuddyChatStreamState) textDelta(w io.Writer, delta string) error {
	if delta == "" {
		return nil
	}
	if !s.messageAdded {
		s.messageAdded = true
		s.messageIndex = s.nextIndex
		s.nextIndex++
		s.messageID = "msg_" + s.responseID
		item := object{"id": s.messageID, "type": "message", "status": "in_progress", "role": "assistant", "phase": "final_answer", "content": []any{}}
		if err := writeWorkBuddyResponseEvent(w, "response.output_item.added", object{"response_id": s.responseID, "output_index": s.messageIndex, "item": item}); err != nil {
			return err
		}
		part := object{"type": "output_text", "text": "", "annotations": []any{}}
		if err := writeWorkBuddyResponseEvent(w, "response.content_part.added", object{"response_id": s.responseID, "output_index": s.messageIndex, "item_id": s.messageID, "content_index": 0, "part": part}); err != nil {
			return err
		}
	}
	s.text += delta
	return writeWorkBuddyResponseEvent(w, "response.output_text.delta", object{"response_id": s.responseID, "output_index": s.messageIndex, "item_id": s.messageID, "content_index": 0, "delta": delta})
}

func (s *workbuddyChatStreamState) toolDelta(w io.Writer, raw object) error {
	index := int(number(raw["index"]))
	if index < 0 || index >= 512 {
		return errors.New("Invalid Copilot Chat tool index")
	}
	state := s.tools[index]
	if state == nil {
		state = &workbuddyChatToolState{Index: index}
		s.tools[index] = state
	}
	if id := str(raw["id"]); id != "" {
		if state.ID != "" && state.ID != id {
			return errors.New("Copilot Chat tool ID changed mid-stream")
		}
		state.ID = id
	}
	state.Name += str(nested(raw, "function", "name"))
	args := str(nested(raw, "function", "arguments"))
	state.Arguments.WriteString(args)
	if signature := str(nested(raw, "extra_content", "google", "thought_signature")); signature != "" {
		state.Signature = signature
	}
	if state.ID == "" || state.Name == "" {
		return nil
	}
	if !state.Added && args == "" {
		return nil
	}
	if !state.Added {
		state.Added = true
		state.ItemID = "fc_" + state.ID
		state.Index = s.nextIndex
		s.nextIndex++
		item := object{"id": state.ItemID, "type": "function_call", "status": "in_progress", "call_id": state.ID, "name": s.plan.names.Original(state.Name), "arguments": ""}
		if err := writeWorkBuddyResponseEvent(w, "response.output_item.added", object{"response_id": s.responseID, "output_index": state.Index, "item": item}); err != nil {
			return err
		}
	}
	if args != "" {
		return writeWorkBuddyResponseEvent(w, "response.function_call_arguments.delta", object{"response_id": s.responseID, "output_index": state.Index, "item_id": state.ItemID, "delta": args})
	}
	return nil
}

func (s *workbuddyChatStreamState) finishOutput(w io.Writer) error {
	signatures := map[string]string{}
	if s.reasoningAdded || s.opaque != "" {
		if !s.reasoningAdded {
			s.reasoningAdded = true
			s.reasoningIndex = s.nextIndex
			s.nextIndex++
			s.reasoningID = fmt.Sprintf("rs_%s_%d", s.responseID, s.reasoningIndex)
			item := object{"id": s.reasoningID, "type": "reasoning", "summary": []any{}}
			if err := writeWorkBuddyResponseEvent(w, "response.output_item.added", object{"response_id": s.responseID, "output_index": s.reasoningIndex, "item": item}); err != nil {
				return err
			}
		}
	}
	indices := make([]int, 0, len(s.tools))
	for index := range s.tools {
		indices = append(indices, index)
	}
	sort.Ints(indices)
	for _, index := range indices {
		state := s.tools[index]
		if state.ID == "" || state.Name == "" {
			return errors.New("Copilot Chat stream ended with an incomplete tool call")
		}
		if state.Signature != "" {
			signatures[state.ID] = state.Signature
		}
	}
	envelope := encodeWorkBuddyChatEnvelope(str(s.plan.route.Model["id"]), s.opaque, signatures)
	if s.reasoningAdded {
		if s.reasoningText != "" {
			if err := writeWorkBuddyResponseEvent(w, "response.reasoning_summary_text.done", object{"response_id": s.responseID, "output_index": s.reasoningIndex, "item_id": s.reasoningID, "summary_index": 0, "text": s.reasoningText}); err != nil {
				return err
			}
			part := object{"type": "summary_text", "text": s.reasoningText}
			if err := writeWorkBuddyResponseEvent(w, "response.reasoning_summary_part.done", object{"response_id": s.responseID, "output_index": s.reasoningIndex, "item_id": s.reasoningID, "summary_index": 0, "part": part}); err != nil {
				return err
			}
		}
		item := object{"id": s.reasoningID, "type": "reasoning", "summary": []any{}}
		if s.reasoningText != "" {
			item["summary"] = []any{object{"type": "summary_text", "text": s.reasoningText}}
		}
		if envelope != "" {
			item["encrypted_content"] = envelope
		}
		if err := writeWorkBuddyResponseEvent(w, "response.output_item.done", object{"response_id": s.responseID, "output_index": s.reasoningIndex, "item": item}); err != nil {
			return err
		}
		s.output = append(s.output, workbuddyIndexedOutput{index: s.reasoningIndex, item: item})
	}
	if s.messageAdded {
		if err := writeWorkBuddyResponseEvent(w, "response.output_text.done", object{"response_id": s.responseID, "output_index": s.messageIndex, "item_id": s.messageID, "content_index": 0, "text": s.text}); err != nil {
			return err
		}
		part := object{"type": "output_text", "text": s.text, "annotations": []any{}}
		if err := writeWorkBuddyResponseEvent(w, "response.content_part.done", object{"response_id": s.responseID, "output_index": s.messageIndex, "item_id": s.messageID, "content_index": 0, "part": part}); err != nil {
			return err
		}
		item := object{"id": s.messageID, "type": "message", "status": "completed", "role": "assistant", "phase": "final_answer", "content": []any{part}}
		if err := writeWorkBuddyResponseEvent(w, "response.output_item.done", object{"response_id": s.responseID, "output_index": s.messageIndex, "item": item}); err != nil {
			return err
		}
		s.output = append(s.output, workbuddyIndexedOutput{index: s.messageIndex, item: item})
	}
	for _, index := range indices {
		state := s.tools[index]
		arguments := state.Arguments.String()
		if arguments == "" {
			arguments = "{}"
		}
		if !state.Added {
			state.Added = true
			state.Index = s.nextIndex
			s.nextIndex++
			state.ItemID = "fc_" + state.ID
			item := object{"id": state.ItemID, "type": "function_call", "status": "in_progress", "call_id": state.ID, "name": s.plan.names.Original(state.Name), "arguments": ""}
			if err := writeWorkBuddyResponseEvent(w, "response.output_item.added", object{"response_id": s.responseID, "output_index": state.Index, "item": item}); err != nil {
				return err
			}
			if arguments != "{}" {
				if err := writeWorkBuddyResponseEvent(w, "response.function_call_arguments.delta", object{"response_id": s.responseID, "output_index": state.Index, "item_id": state.ItemID, "delta": arguments}); err != nil {
					return err
				}
			}
		}
		if err := writeWorkBuddyResponseEvent(w, "response.function_call_arguments.done", object{"response_id": s.responseID, "output_index": state.Index, "item_id": state.ItemID, "arguments": arguments}); err != nil {
			return err
		}
		item := object{"id": state.ItemID, "type": "function_call", "status": "completed", "call_id": state.ID, "name": s.plan.names.Original(state.Name), "arguments": arguments}
		if state.Signature != "" {
			item["extra_content"] = object{"google": object{"thought_signature": state.Signature}}
		}
		if err := writeWorkBuddyResponseEvent(w, "response.output_item.done", object{"response_id": s.responseID, "output_index": state.Index, "item": item}); err != nil {
			return err
		}
		s.output = append(s.output, workbuddyIndexedOutput{index: state.Index, item: item})
		s.plan.history.record(s.plan.scope, state.ID, workbuddyCachedCall{Name: state.Name, Arguments: arguments, Signature: state.Signature, Opaque: s.opaque})
	}
	return nil
}

func (a *App) workbuddyChatStream(input io.Reader, output io.Writer, plan *workbuddyChatPlan) error {
	state := newWorkBuddyChatStreamState(plan)
	err := sse.Read(input, func(event sse.Event) error {
		value, _ := event.Data()
		if value == nil {
			for _, line := range event.Lines {
				if data, ok := strings.CutPrefix(line, "data:"); ok && strings.TrimSpace(data) == "[DONE]" {
					state.doneMarker = true
					return nil
				}
			}
			return nil
		}
		if detail := parseError(value); detail != nil {
			return fmt.Errorf("Copilot Chat stream error: %s", str(detail["message"]))
		}
		if id := str(value["id"]); id != "" {
			state.responseID = workbuddyResponseID(id)
		}
		if model := str(value["model"]); model != "" {
			state.model = wbmodel.RouteClientID(plan.route)
		}
		if created := int64(number(value["created"])); created > 0 {
			state.created = created
		}
		if usage := obj(value["usage"]); usage != nil {
			state.usage = workbuddyChatUsage(usage)
		}
		if err := state.start(output); err != nil {
			return err
		}
		for _, raw := range arr(value["choices"]) {
			choice := obj(raw)
			if int(number(choice["index"])) != 0 {
				continue
			}
			delta := obj(choice["delta"])
			if opaque := str(delta["reasoning_opaque"]); opaque != "" {
				state.opaque = opaque
			}
			if reasoning := chatReasoning(delta); reasoning != "" {
				if err := state.reasoningDelta(output, reasoning); err != nil {
					return err
				}
			}
			if text := str(delta["content"]); text != "" {
				if err := state.textDelta(output, text); err != nil {
					return err
				}
			}
			for _, call := range arr(delta["tool_calls"]) {
				if err := state.toolDelta(output, obj(call)); err != nil {
					return err
				}
			}
			if finish := str(choice["finish_reason"]); finish != "" {
				state.finish = finish
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if !state.doneMarker || state.finish == "" {
		return io.ErrUnexpectedEOF
	}
	if err := state.finishOutput(output); err != nil {
		return err
	}
	status, incomplete := workbuddyResponseStatus(state.finish)
	if state.usage == nil {
		state.usage = workbuddyChatUsage(nil)
	}
	response := state.base(status, state.completedOutput())
	if incomplete != "" {
		response["incomplete_details"] = object{"reason": incomplete}
		return writeWorkBuddyResponseEvent(output, "response.incomplete", object{"response": response})
	}
	return writeWorkBuddyResponseEvent(output, "response.completed", object{"response": response})
}
