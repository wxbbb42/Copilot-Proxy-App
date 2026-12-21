package activity

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

type usage struct {
	input, output, cached int64
	reported              bool
}
type counts struct {
	Input        *int64 `json:"input_tokens"`
	Output       *int64 `json:"output_tokens"`
	Prompt       *int64 `json:"prompt_tokens"`
	Completion   *int64 `json:"completion_tokens"`
	Cache        int64  `json:"cache_read_input_tokens"`
	InputDetails struct {
		Cached int64 `json:"cached_tokens"`
	} `json:"input_tokens_details"`
	PromptDetails struct {
		Cached int64 `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
}
type metadata struct {
	Type              string
	Status            string
	Error             json.RawMessage
	Usage             *counts
	Response, Message *struct{ Usage *counts }
	Delta             json.RawMessage
	Block             *struct{ Type string } `json:"content_block"`
	Choices           []struct {
		Finish string `json:"finish_reason"`
		Delta  struct {
			Reasoning string `json:"reasoning_content"`
		}
	}
}
type observedBody struct {
	io.ReadCloser
	request      *request
	stream, skip bool
	buffer       []byte
}

// Inspect small metadata frames as the gateway reads them. No read-ahead,
// independent stream reader, transcript storage or changes to forwarded bytes.
func Observe(ctx context.Context, res *http.Response) {
	r := current(ctx)
	if r == nil || res == nil {
		return
	}
	r.meter.mu.Lock()
	r.status = res.StatusCode
	r.stream = strings.Contains(strings.ToLower(res.Header.Get("Content-Type")), "text/event-stream")
	r.last = time.Now()
	r.meter.mu.Unlock()
	if res.StatusCode >= 400 || res.Body == nil {
		return
	}
	res.Body = &observedBody{ReadCloser: res.Body, request: r, stream: strings.Contains(strings.ToLower(res.Header.Get("Content-Type")), "text/event-stream")}
}
func (b *observedBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	r := b.request
	if n > 0 {
		r.meter.mu.Lock()
		if !b.stream {
			r.last = time.Now()
			r.phase = "Streaming"
		}
		if r.first.IsZero() {
			r.first = time.Now()
		}
		r.meter.mu.Unlock()
		data := p[:n]
		if b.stream {
			for len(data) > 0 {
				part, rest, found := bytes.Cut(data, []byte{'\n'})
				b.add(part)
				if found {
					b.parse()
				}
				data = rest
			}
		} else {
			b.add(data)
		}
	}
	if err == io.EOF {
		b.parse()
	} else if err != nil {
		r.meter.mu.Lock()
		r.failed = true
		r.meter.mu.Unlock()
	}
	return n, err
}
func (b *observedBody) add(data []byte) {
	if len(b.buffer)+len(data) > 256<<10 {
		b.skip = true
	}
	if !b.skip {
		b.buffer = append(b.buffer, data...)
	}
}
func (b *observedBody) parse() {
	data := bytes.TrimSpace(b.buffer)
	b.buffer = b.buffer[:0]
	if b.skip {
		b.skip = false
		return
	}
	if b.stream {
		if !bytes.HasPrefix(data, []byte("data:")) {
			return
		}
		data = bytes.TrimSpace(data[5:])
	}
	if b.stream && bytes.Equal(data, []byte("[DONE]")) {
		r := b.request
		r.meter.mu.Lock()
		r.terminal = r.terminal || r.chatFinished
		r.meter.mu.Unlock()
		return
	}
	if len(data) == 0 || data[0] != '{' {
		return
	}
	// Ignore fields outside the small set of provider metadata we consume.
	var v metadata
	if json.Unmarshal(data, &v) != nil {
		return
	}
	var delta struct{ Type string }
	if len(v.Delta) > 0 && v.Delta[0] == '{' {
		_ = json.Unmarshal(v.Delta, &delta)
	}
	thinking := strings.HasPrefix(v.Type, "response.reasoning") && strings.HasSuffix(v.Type, ".delta") || delta.Type == "thinking_delta" || (v.Block != nil && v.Block.Type == "thinking")
	for _, c := range v.Choices {
		thinking = thinking || c.Delta.Reasoning != ""
	}
	r := b.request
	r.meter.mu.Lock()
	defer r.meter.mu.Unlock()
	if v.Type == "ping" || v.Type == "keepalive" || v.Type == "response.in_progress" {
		return
	}
	if v.Type != "" || len(v.Choices) > 0 || v.Usage != nil {
		r.last = time.Now()
	}
	if v.Type == "response.completed" || v.Type == "message_stop" {
		r.terminal = true
	}
	if v.Type == "response.incomplete" || v.Status == "incomplete" {
		r.incomplete = true
	}
	for _, choice := range v.Choices {
		if choice.Finish != "" {
			r.chatFinished = true
		}
		if choice.Finish == "length" || choice.Finish == "content_filter" {
			r.incomplete = true
		}
	}
	if thinking {
		r.phase = "Thinking"
	} else if v.Type != "" || len(v.Choices) > 0 {
		r.phase = "Streaming"
	}
	if v.Type == "error" || v.Type == "response.failed" || v.Status == "failed" || (len(v.Error) > 0 && string(v.Error) != "null") {
		r.failed = true
	}
	u := v.Usage
	if u == nil && v.Response != nil {
		u = v.Response.Usage
	}
	if u == nil && v.Message != nil {
		u = v.Message.Usage
	}
	if u == nil {
		return
	}
	if u.Input == nil {
		u.Input = u.Prompt
	}
	if u.Output == nil {
		u.Output = u.Completion
	}
	if u.Input != nil {
		r.tokens.input = max(0, *u.Input)
		r.tokens.reported = true
	}
	if u.Output != nil {
		r.tokens.output = max(0, *u.Output)
		r.tokens.reported = true
	}
	r.tokens.cached = max(r.tokens.cached, u.Cache, u.InputDetails.Cached, u.PromptDetails.Cached)
}
