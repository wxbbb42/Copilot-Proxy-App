package bridge

import (
	"github.com/wxbbb42/Copilot-Proxy-App/internal/activity"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestQuitWaitClosesAdmissionAndCanBeCancelled(t *testing.T) {
	a := testApp(t, nil)
	started, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		a.tracked("codex", func(w http.ResponseWriter, r *http.Request) { close(started); <-release; w.WriteHeader(200) })(httptest.NewRecorder(), httptest.NewRequest("POST", "/v1/responses", nil))
	}()
	<-started
	call := func() int {
		w := httptest.NewRecorder()
		a.tracked("grok", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })(w, httptest.NewRequest("POST", "/v1/responses", nil))
		return w.Code
	}
	if a.PrepareQuit(false) != 1 || call() != 200 {
		t.Error("preflight must leave admission open while running")
	}
	if a.PrepareQuit(true) != 1 || call() != 503 {
		t.Error("draining must reject new requests")
	}
	if controlCall(a, "/api/quit/cancel", object{}).Code != 200 || call() != 200 {
		t.Error("cannot resume")
	}
	close(release)
	<-done
	if a.PrepareQuit(false) != 0 || call() != 503 {
		t.Fatal("idle preflight must atomically block new requests")
	}
	a.CancelQuit()
}
func TestPartialDisconnectReportsRemainingClient(t *testing.T) {
	a := testApp(t, nil)
	a.state = session{Token: "test", Codex: true, Antigravity: true}
	if err := os.MkdirAll(a.path(""), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(a.path("antigravity-config-state.json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(a.path("antigravity-config-state.json"))
	if err := a.disconnect(); err == nil || !strings.Contains(err.Error(), "Antigravity") {
		t.Fatal(err)
	}
	if a.state.Codex || !a.state.Antigravity || a.state.Token == "" {
		t.Fatal("partial restore not reflected")
	}
	s, err := a.readStartupSession()
	if err != nil || s.Codex || !s.Antigravity {
		t.Fatal("partial state not saved", err)
	}
}
func TestRefreshRemovalNoticeSurvivesUntilViewed(t *testing.T) {
	s := session{Antigravity: true}
	old := map[string]picker{"antigravity": {digest: "old"}}
	next := map[string]picker{"antigravity": {digest: "new"}}
	pending := map[string]bool{}
	refreshSummary(s, old, next, nil, nil, false, pending)
	if !pending["antigravity"] {
		t.Fatal("missing reopen notice")
	}
	report, _, _ := refreshSummary(s, next, next, nil, nil, true, pending)
	if !strings.Contains(report, "managed window only") || pending["antigravity"] {
		t.Fatal(report)
	}
}
func TestStorageNoticeUsesActualWireKey(t *testing.T) {
	a := testApp(t, nil)
	a.meter = activity.New("")
	out := controlCall(a, "/api/status", nil)
	if !strings.Contains(out.Body.String(), `"unsaved":true`) || !strings.Contains(out.Body.String(), `"storage":"Session only`) {
		t.Fatal(out.Body.String())
	}
}

func TestPauseDoesNotInterruptUnseenRequests(t *testing.T) {
	a := testApp(t, nil)
	a.state = session{Token: "synthetic", Grok: true}
	if !a.admission.enter("grok") {
		t.Fatal("not admitted")
	}
	defer a.admission.leave("grok")
	if out := controlCall(a, "/api/toggle-grok", object{}); out.Code != 409 || !a.snapshot().Grok {
		t.Fatal("stale UI interrupted request", out.Code)
	}
	if !a.admission.hold("grok", 1) {
		t.Fatal("confirmed count")
	}
	if a.admission.enter("grok") || !a.admission.enter("claude") {
		t.Fatal("wrong scope")
	}
	a.admission.leave("claude")
	a.admission.release()
	if out := controlCall(a, "/api/toggle-grok", object{"interruptCount": 1}); out.Code != 200 || a.snapshot().Grok {
		t.Fatal("confirmed pause", out.Code)
	}
}
