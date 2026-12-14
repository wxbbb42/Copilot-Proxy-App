package bridge

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

type claudeResponsesState struct {
	parts           map[int]*claudeStreamBlock
	summaries       map[int]string
	tool, reasoning *claudeStreamBlock
	id, encrypted   string
	carried         bool
}
type claudeResponsesReader struct {
	blocks  *claudeBlockWriter
	model   string
	outputs map[string]*claudeResponsesState
	ids     map[string]string
	hasTool bool
}

func (r *claudeResponsesReader) state(e object) (*claudeResponsesState, error) {
	id := str(e["item_id"])
	if id == "" {
		id = str(nested(e, "item", "id"))
	}
	key := ""
	if n, ok := e["output_index"]; ok {
		key = fmt.Sprint(n)
	} else {
		key = r.ids[id]
		if key == "" {
			key = id
		}
	}
	if key == "" {
		return nil, errors.New("Copilot returned an output item without an index or ID")
	}
	if id != "" {
		r.ids[id] = key
	}
	s := r.outputs[key]
	if s == nil {
		s = &claudeResponsesState{parts: map[int]*claudeStreamBlock{}, summaries: map[int]string{}}
		r.outputs[key] = s
	}
	return s, nil
}
func (r *claudeResponsesReader) tool(s *claudeResponsesState) *claudeStreamBlock {
	r.hasTool = true
	if s.tool == nil {
		s.tool = r.blocks.add("tool_use")
	}
	return s.tool
}
func (r *claudeResponsesReader) text(s *claudeResponsesState, i int) *claudeStreamBlock {
	if s.parts[i] == nil {
		s.parts[i] = r.blocks.add("text")
	}
	return s.parts[i]
}
func (r *claudeResponsesReader) thinking(s *claudeResponsesState) *claudeStreamBlock {
	if s.reasoning == nil {
		s.reasoning = r.blocks.add("thinking")
	}
	return s.reasoning
}
func (r *claudeResponsesReader) summary(s *claudeResponsesState, i int, value string, full bool) {
	if value == "" {
		return
	}
	if full {
		s.summaries[i] = value
	} else {
		s.summaries[i] += value
	}
	indexes := []int{}
	for i := range s.summaries {
		indexes = append(indexes, i)
	}
	sort.Ints(indexes)
	texts := []string{}
	for _, i := range indexes {
		texts = append(texts, s.summaries[i])
	}
	streamSnapshot(r.thinking(s), strings.Join(texts, "\n"))
}
func (r *claudeResponsesReader) item(s *claudeResponsesState, item object, done bool) {
	switch item["type"] {
	case "function_call":
		b := r.tool(s)
		if b.id == "" {
			b.id = str(item["call_id"])
		}
		if b.name == "" {
			b.name = str(item["name"])
		}
		streamSnapshot(b, str(item["arguments"]))
		if done && b.value != "" {
			b.done = true
		}
	case "message":
		for i, v := range arr(item["content"]) {
			p := obj(v)
			if p["type"] != "output_text" && p["type"] != "refusal" {
				continue
			}
			b := r.text(s, i)
			value := str(p["text"])
			if p["type"] == "refusal" {
				value = str(p["refusal"])
			}
			streamSnapshot(b, value)
			if done && b.value != "" {
				b.done = true
			}
		}
	case "reasoning":
		b := r.thinking(s)
		if s.id == "" {
			s.id = str(item["id"])
		}
		streamSnapshot(b, reasoningText(item))
		if s.encrypted == "" {
			s.encrypted = str(item["encrypted_content"])
		}
		if done {
			summaries := arr(item["summary"])
			if len(summaries) == 0 {
				summaries = []any{}
				if b.value != "" {
					summaries = append(summaries, object{"type": "summary_text", "text": b.value})
				}
			}
			if s.encrypted != "" && !s.carried {
				carrier := b
				before := -1
				if b.closed {
					carrier = r.blocks.add("thinking")
					before = b.before
				}
				carrier.signature = reasoningSignature(object{"type": "reasoning", "id": s.id, "summary": summaries, "encrypted_content": s.encrypted}, r.model, before)
				carrier.done = true
				s.carried = true
			}
			b.done = true
		}
	}
}
func (r *claudeResponsesReader) receive(e object) error {
	typ := str(e["type"])
	// Annotation, progress and other metadata must not open a Messages block
	// or require the output index that only content events need.
	switch typ {
	case "response.output_item.added", "response.output_item.done",
		"response.function_call_arguments.delta", "response.function_call_arguments.done",
		"response.output_text.delta", "response.output_text.done", "response.refusal.delta", "response.refusal.done",
		"response.content_part.added", "response.content_part.done",
		"response.reasoning_summary_text.delta", "response.reasoning_summary_text.done",
		"response.reasoning_text.delta", "response.reasoning_text.done", "response.reasoning.delta", "response.reasoning.done",
		"response.reasoning_summary_part.done":
	default:
		return nil
	}
	s, err := r.state(e)
	if err != nil {
		return err
	}
	done := strings.HasSuffix(typ, ".done")
	switch {
	case strings.HasPrefix(typ, "response.output_item."):
		r.item(s, obj(e["item"]), done)
	case strings.HasPrefix(typ, "response.function_call_arguments."):
		b := r.tool(s)
		if b.id == "" {
			b.id = str(e["call_id"])
		}
		if b.name == "" {
			b.name = str(e["name"])
		}
		if done {
			streamSnapshot(b, str(e["arguments"]))
		} else {
			b.value += str(e["delta"])
		}
	case strings.HasPrefix(typ, "response.output_text.") || strings.HasPrefix(typ, "response.refusal."):
		b := r.text(s, int(number(e["content_index"])))
		if done {
			value := str(e["text"])
			if value == "" {
				value = str(e["refusal"])
			}
			streamSnapshot(b, value)
		} else {
			b.value += str(e["delta"])
		}
	case strings.HasPrefix(typ, "response.content_part."):
		p := obj(e["part"])
		if p["type"] != "output_text" && p["type"] != "refusal" {
			return nil
		}
		b := r.text(s, int(number(e["content_index"])))
		value := str(p["text"])
		if p["type"] == "refusal" {
			value = str(p["refusal"])
		}
		streamSnapshot(b, value)
		if done && b.value != "" {
			b.done = true
		}
	case typ == "response.reasoning_summary_part.done":
		r.summary(s, int(number(e["summary_index"])), str(nested(e, "part", "text")), true)
	default:
		index := e["summary_index"]
		if index == nil {
			index = e["content_index"]
		}
		value := str(e["delta"])
		if done {
			value = str(e["text"])
		}
		r.summary(s, int(number(index)), value, done)
	}
	return nil
}
func (r *claudeResponsesReader) complete(body object) (string, error) {
	for i, item := range arr(body["output"]) {
		s, e := r.state(object{"output_index": i, "item": item})
		if e != nil {
			return "", e
		}
		r.item(s, obj(item), true)
	}
	for _, s := range r.outputs {
		for _, b := range s.parts {
			b.done = true
		}
		if s.tool != nil {
			s.tool.done = true
		}
		if s.reasoning != nil && !s.reasoning.done {
			r.item(s, object{"type": "reasoning"}, true)
		}
	}
	return claudeStopReason(str(body["status"]), r.hasTool, str(nested(body, "incomplete_details", "reason"))), nil
}
