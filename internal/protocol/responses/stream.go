package responses

import (
	"io"
	"strings"

	"github.com/wxbbb42/Copilot-Proxy-App/internal/protocol/jsonx"
	"github.com/wxbbb42/Copilot-Proxy-App/internal/protocol/sse"
)

type object = map[string]any

type sseIDs struct {
	response string
	items    map[int][2]string
	alias    ModelAlias
}

func (n *sseIDs) normalize(event object) bool {
	if n.items == nil {
		n.items = map[int][2]string{}
	}
	changed := false
	fix := func(owner object, key string, state *string) {
		if value := jsonx.String(owner[key]); value != "" {
			if *state == "" {
				*state = value
			} else if value != *state {
				owner[key] = *state
				changed = true
			}
		}
	}
	item := func(v object, index int) {
		state := n.items[index]
		fix(v, "id", &state[0])
		fix(v, "call_id", &state[1])
		n.items[index] = state
	}
	if response := jsonx.Object(event["response"]); response != nil {
		if n.alias.From != "" && n.alias.From != n.alias.To {
			if response["model"] == n.alias.From {
				response["model"] = n.alias.To
				changed = true
			}
			for key, value := range jsonx.Object(response["headers"]) {
				if strings.EqualFold(key, "openai-model") && value == n.alias.From {
					jsonx.Object(response["headers"])[key] = n.alias.To
					changed = true
				}
			}
		}
		fix(response, "id", &n.response)
		for i, v := range jsonx.Array(response["output"]) {
			item(jsonx.Object(v), i)
		}
	}
	fix(event, "response_id", &n.response)
	if value, ok := event["output_index"].(float64); ok && value == float64(int(value)) {
		i := int(value)
		item(jsonx.Object(event["item"]), i)
		state := n.items[i]
		fix(event, "item_id", &state[0])
		fix(event, "call_id", &state[1])
		n.items[i] = state
	}
	return changed
}
func Normalize(r io.Reader, w io.Writer, onEvent func(object)) error {
	return Stream(r, w, onEvent, ModelAlias{}, nil)
}

// Stream preserves untouched frames byte-for-byte and applies adapter edits
// after the observer has seen the original event.
func Stream(r io.Reader, w io.Writer, onEvent func(object), alias ModelAlias, edit func(object) bool) error {
	ids := sseIDs{alias: alias}
	write := func(e sse.Event) error {
		event, name := e.Data()
		if event != nil {
			if onEvent != nil && event["type"] == nil && name != "" {
				observed := jsonx.Clone(event)
				observed["type"] = name
				onEvent(observed)
			} else if onEvent != nil {
				onEvent(event)
			}
			changed := ids.normalize(event)
			if edit != nil {
				changed = edit(event) || changed
			}
			if changed {
				e = e.WithData(event)
			}
		}
		text := e.Raw
		if text == "" {
			text = strings.Join(e.Lines, e.LineEnding) + e.Suffix
		}
		_, err := io.WriteString(w, text)
		if err == nil {
			if f, ok := w.(interface{ Flush() }); ok {
				f.Flush()
			}
		}
		return err
	}
	return sse.Read(r, write)
}
