package activity

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLiveStreamAndDailyTotals(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.json")
	m := New(path)
	m.Track("codex", httptest.NewRecorder(), httptest.NewRequest("POST", "/v1/responses", nil), func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		Model(ctx, "gpt-test")
		Saved(ctx, 2<<20)
		Sending(ctx)
		Waiting(ctx)
		if !strings.HasPrefix(m.Snapshot(time.Now()).Labels["codex"], "Waiting") {
			t.Fatal("waiting")
		}
		if !strings.HasPrefix(m.Snapshot(time.Now().Add(time.Minute)).Labels["codex"], "Stalled") {
			t.Fatal("stall")
		}
		input := `data: {"type":"response.reasoning_summary_text.delta","delta":"private text"}` + "\r\n"
		end := `data: {"type":"response.completed","response":{"usage":{"input_tokens":240,"output_tokens":50,"input_tokens_details":{"cached_tokens":64}}}}` + "\n\n"
		res := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(input + end))}
		Observe(ctx, res)
		b := make([]byte, len(input))
		if _, err := io.ReadFull(res.Body, b[:5]); err != nil {
			t.Fatal(err)
		}
		if _, err := io.ReadFull(res.Body, b[5:]); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(m.Snapshot(time.Now()).Labels["codex"], "Thinking") {
			t.Fatal("missing reasoning phase")
		}
		tail, err := io.ReadAll(res.Body)
		if err != nil || string(append(b, tail...)) != input+end {
			t.Fatal("stream changed")
		}
		w.(http.Flusher).Flush()
	})
	m.Flush()
	raw, err := os.ReadFile(path)
	if err != nil || bytes.Contains(raw, []byte("private text")) {
		t.Fatal("invalid persistence", err)
	}
	s := New(path).Snapshot(time.Now())
	if s.Count != 0 || s.Labels["codex"] != "Idle" || s.Today.Requests != 1 || s.Today.Tokens != "240 in · 50 out · 64 cached" || s.Today.Saved != "2.0 MiB" || len(s.Today.Models) != 1 {
		t.Fatal(s)
	}
	later := New(path).Snapshot(time.Now().AddDate(0, 0, 6))
	if later.Today.Requests != 0 || later.Week.Requests != 1 {
		t.Fatal(later)
	}
	if New(path).Snapshot(time.Now().AddDate(0, 0, 7)).Week.Requests != 0 {
		t.Fatal("expired")
	}
}
func TestRetriesAndErrorStates(t *testing.T) {
	m := New("")
	m.Track("grok", httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil), func(w http.ResponseWriter, r *http.Request) {
		Sending(r.Context())
		Sending(r.Context())
		if !strings.Contains(m.Snapshot(time.Now()).Labels["grok"], "Retrying") {
			t.Fatal("retry")
		}
		w.WriteHeader(429)
	})
	m.Track("grok", httptest.NewRecorder(), httptest.NewRequest("GET", "/v1/models", nil), func(http.ResponseWriter, *http.Request) {})
	m.Track("codex", httptest.NewRecorder(), httptest.NewRequest("POST", "/api", nil), func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) })
	s := m.Snapshot(time.Now())
	if s.Today.Requests != 1 || s.Today.Failed != 1 || s.Labels["grok"] != "Rate limited" || m.Snapshot(time.Now().Add(time.Minute)).Labels["grok"] != "Idle" {
		t.Fatal(s)
	}
}
func TestConcurrentCallsAndCancel(t *testing.T) {
	m := New("")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.Track("claude", httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, "POST", "/", nil), func(w http.ResponseWriter, r *http.Request) {
		Sending(r.Context())
		m.Track("claude", httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil), func(w http.ResponseWriter, r *http.Request) {
			Sending(r.Context())
			s := m.Snapshot(time.Now())
			if s.Count != 2 || !strings.Contains(s.Labels["claude"], "2 running") {
				t.Fatal(s)
			}
		})
		cancel()
	})
	s := m.Snapshot(time.Now())
	if s.Count != 0 || s.Today.Cancelled != 1 || s.Today.Requests != 2 {
		t.Fatal(s)
	}
}

func TestAnthropicAndChatCounters(t *testing.T) {
	m := New("")
	cases := []string{
		"data: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":4,\"cache_read_input_tokens\":2}}}\n\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"thinking_delta\"}}\n\ndata: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":8}}\n\n",
		"data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"x\"}}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":7,\"prompt_tokens_details\":{\"cached_tokens\":4}}}\n\n",
	}
	for _, input := range cases {
		m.Track("claude", httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil), func(w http.ResponseWriter, r *http.Request) {
			Sending(r.Context())
			res := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(input))}
			Observe(r.Context(), res)
			if _, err := io.Copy(w, res.Body); err != nil {
				t.Fatal(err)
			}
		})
	}
	if s := m.Snapshot(time.Now()); s.Today.Tokens != "14 in · 15 out · 6 cached" {
		t.Fatal(s)
	}
}
func TestOversizedFrameAndFailedStream(t *testing.T) {
	m := New("")
	m.Track("antigravity", httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil), func(w http.ResponseWriter, r *http.Request) {
		Sending(r.Context())
		data := "data: " + strings.Repeat("x", 300<<10) + "\n\ndata: {\"type\":\"response.failed\"}\n\n"
		res := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(data))}
		Observe(r.Context(), res)
		raw, err := io.ReadAll(res.Body)
		if err != nil || string(raw) != data {
			t.Fatal("large frame was altered")
		}
	})
	if m.Snapshot(time.Now()).Today.Failed != 1 {
		t.Fatal("stream failure lost")
	}
}

func TestTerminalEvidenceAndCoverage(t *testing.T) {
	m := New("")
	for _, wire := range []string{
		"data: {\"type\":\"response.incomplete\"}\n\ndata: [DONE]\n\n",
		"data: {\"type\":\"response.output_text.delta\",\"delta\":\"partial\"}\n\n",
		"data: {\"type\":\"message_stop\"}\n\n",
		"data: {\"choices\":[{\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n",
		"data: {\"type\":\"response.completed\",\"response\":{\"usage\":{\"input_tokens\":1}}}\n\n",
	} {
		m.Track("codex", httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil), func(w http.ResponseWriter, r *http.Request) {
			Sending(r.Context())
			res := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(wire))}
			Observe(r.Context(), res)
			if _, err := io.Copy(w, res.Body); err != nil {
				t.Fatal(err)
			}
		})
	}
	s := m.Snapshot(time.Now())
	if s.Today.Incomplete != 2 || s.Today.Success != "60%" || s.Today.Reports != 1 || s.Week.Incomplete != 2 || !strings.Contains(s.Today.Summary, "1/5") {
		t.Fatal(s)
	}
}
func TestAbortAfterHTTP200AndOverlappingRateLimit(t *testing.T) {
	m := New("")
	func() {
		defer func() {
			if recover() != http.ErrAbortHandler {
				t.Fatal("abort not propagated")
			}
		}()
		m.Track("antigravity", httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil), func(w http.ResponseWriter, r *http.Request) {
			Sending(r.Context())
			w.WriteHeader(200)
			panic(http.ErrAbortHandler)
		})
	}()
	m.Track("codex", httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil), func(w http.ResponseWriter, r *http.Request) {
		Sending(r.Context())
		m.Track("codex", httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil), func(w http.ResponseWriter, r *http.Request) {
			Sending(r.Context())
			w.WriteHeader(429)
		})
		s := m.Snapshot(time.Now())
		if !strings.Contains(s.Labels["codex"], "Rate limited") || s.Running["codex"] != 1 {
			t.Fatal(s)
		}
	})
	if s := m.Snapshot(time.Now()); s.Today.Failed != 2 {
		t.Fatal(s)
	}
}
func TestHeartbeatDoesNotResetProgress(t *testing.T) {
	m := New("")
	m.Track("claude", httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil), func(w http.ResponseWriter, r *http.Request) {
		Sending(r.Context())
		res := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(": heartbeat\n\ndata: {\"type\":\"ping\"}\n\n"))}
		Observe(r.Context(), res)
		current(r.Context()).last = time.Now().Add(-time.Minute)
		io.Copy(w, res.Body)
		if !strings.HasPrefix(m.Snapshot(time.Now()).Labels["claude"], "Stalled") {
			t.Fatal("heartbeat hid stall")
		}
	})
}
