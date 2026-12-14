package bridge

import (
	"errors"
)

type claudeChatTool struct {
	tool, carrier *claudeStreamBlock
	thought       string
}
type claudeChatReader struct {
	blocks  *claudeBlockWriter
	model   string
	current *claudeStreamBlock
	tools   map[int]*claudeChatTool
	finish  string
}

func (r *claudeChatReader) switchTo(kind string) *claudeStreamBlock {
	if r.current == nil || r.current.kind != kind {
		if r.current != nil {
			r.current.done = true
		}
		r.current = nil
		if kind != "" {
			r.current = r.blocks.add(kind)
		}
	}
	return r.current
}
func (r *claudeChatReader) receive(e object) {
	choices := arr(e["choices"])
	if len(choices) == 0 {
		return
	}
	choice := obj(choices[0])
	delta := obj(choice["delta"])
	thinking := chatReasoning(delta)
	if thinking != "" || str(delta["reasoning_opaque"]) != "" {
		b := r.switchTo("thinking")
		b.value += thinking
		if s := str(delta["reasoning_opaque"]); s != "" {
			b.signature = chatSignature(r.model, s, "", "")
		}
	}
	if str(delta["content"]) != "" || str(delta["refusal"]) != "" {
		r.switchTo("text").value += str(delta["content"]) + str(delta["refusal"])
	}
	for _, v := range arr(delta["tool_calls"]) {
		call := obj(v)
		r.switchTo("")
		key := int(number(call["index"]))
		state := r.tools[key]
		if state == nil {
			state = &claudeChatTool{}
			r.tools[key] = state
		}
		if sig := str(nested(call, "extra_content", "google", "thought_signature")); sig != "" {
			state.thought = sig
			if state.carrier == nil {
				state.carrier = r.blocks.add("thinking")
			}
		}
		if state.tool == nil {
			state.tool = r.blocks.add("tool_use")
		}
		b := state.tool
		if b.id == "" {
			b.id = str(call["id"])
		}
		if state.carrier != nil && b.id != "" {
			state.carrier.signature = chatSignature(r.model, "", b.id, state.thought)
			state.carrier.done = true
		}
		b.name += str(nested(call, "function", "name"))
		b.value += str(nested(call, "function", "arguments"))
	}
	if f := str(choice["finish_reason"]); f != "" {
		r.finish = f
	}
}
func (r *claudeChatReader) complete(doneMarker bool) (string, error) {
	if r.finish == "" && !doneMarker {
		return "", errors.New("Copilot stream ended before a completion event.")
	}
	r.switchTo("")
	for _, s := range r.tools {
		if s.tool != nil {
			s.tool.done = true
		}
		if s.carrier != nil {
			s.carrier.done = true
		}
	}
	return claudeStopReason(r.finish, len(r.tools) > 0, ""), nil
}
