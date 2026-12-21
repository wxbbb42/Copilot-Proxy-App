package bridge

import (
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

func TestInsightsObserveActualCodexGateway(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	a := testApp(t, func(r *http.Request) (*http.Response, error) {
		close(started)
		select {
		case <-release:
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
		res := response(200, nil)
		res.Header.Set("Content-Type", "text/event-stream")
		res.Body = io.NopCloser(strings.NewReader("data: {\"type\":\"response.completed\",\"response\":{\"usage\":{\"input_tokens\":127,\"output_tokens\":14}}}\n\n"))
		return res, nil
	})
	a.state = session{Username: "fake-user", Token: "synthetic-secret", Codex: true}
	a.bearer = "fake-bearer"
	a.expiry = float64(time.Now().Add(time.Hour).Unix())
	a.meter = a.meterFor(a.state)
	setVerifiedModels(a, []object{compatibleModel("gpt-6-test")})
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		a.tracked("codex", a.codex)(w, httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"gpt-6-test","input":"private message","stream":true}`)))
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("request did not start")
	}
	snap := a.meter.Snapshot(time.Now())
	close(release)
	<-done
	if snap.Count != 1 || snap.Current["codex"] != "gpt-6-test" || w.Code != 200 || !w.Flushed {
		t.Fatal(snap, w.Code, w.Flushed)
	}
	a.flushInsights()
	s := a.meterFor(a.state).Snapshot(time.Now())
	if s.Today.Requests != 1 || s.Today.Tokens != "127 in · 14 out · 0 cached" || s.Today.First == "—" {
		t.Fatal(s)
	}
	if a.meterFor(session{Username: "other", Token: "other"}).Snapshot(time.Now()).Today.Requests != 0 {
		t.Fatal("statistics crossed accounts")
	}
	files, _ := filepath.Glob(a.path("usage-*.json"))
	if len(files) != 1 {
		t.Fatal(files)
	}
	data, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"synthetic-secret", "fake-bearer", "fake-user", "private message"} {
		if strings.Contains(string(data), private) || strings.Contains(files[0], private) {
			t.Fatal("private content persisted")
		}
	}
}
func TestHealthAndCatalogRequestsAreExcluded(t *testing.T) {
	a := testApp(t, nil)
	a.meter = a.meterFor(session{Username: "sample", Token: "test"})
	a.tracked("codex", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })(httptest.NewRecorder(), httptest.NewRequest("GET", "/v1/models", nil))
	if s := a.meter.Snapshot(time.Now()); s.Count != 0 || s.Today.Requests != 0 {
		t.Fatal(s)
	}
	_ = traceInference(context.Background())
	if a.meter.Snapshot(time.Now()).Count != 0 {
		t.Fatal("background probe counted")
	}
}
