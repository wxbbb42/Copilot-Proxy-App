package bridge

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wxbbb42/Copilot-Proxy-App/internal/providers/claude"
)

func refreshFixture(t *testing.T, transport roundTripFunc) *App {
	a := testApp(t, transport)
	a.state = session{Token: "synthetic", Codex: true}
	a.bearer = "synthetic-bearer"
	a.expiry = float64(time.Now().Add(time.Hour).Unix())
	a.options.NativeCatalog = func(context.Context, string) ([]object, error) { return nil, nil }
	a.models.setAccount(a.state.Token)
	return a
}
func waitForReport(t *testing.T, a *App) object {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if report := a.modelRefreshStatus(); report["running"] == false {
			return report
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("refresh timed out")
	return nil
}
func manualRefresh(t *testing.T, a *App) object {
	t.Helper()
	r := controlCall(a, "/api/models/refresh", object{})
	if r.Code != 200 {
		t.Fatal(r.Code, r.Body.String())
	}
	report := waitForReport(t, a)
	if str(report["id"]) == "" || !strings.Contains(r.Body.String(), str(report["id"])) {
		t.Fatal(report)
	}
	return report
}

func TestManualRefreshOnlyChecksAddedAndChangedModels(t *testing.T) {
	var lists, checks atomic.Int32
	raw := []object{compatibleModel("gpt-6-astra")}
	a := refreshFixture(t, func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/models":
			lists.Add(1)
			return response(200, object{"data": raw}), nil
		case "/v1/responses":
			checks.Add(1)
			return successfulProbe(), nil
		}
		return nil, errors.New("unexpected endpoint")
	})
	manualRefresh(t, a)
	path := a.path("codex-model-catalog.json")
	stat, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	manualRefresh(t, a)
	again, err := os.Stat(path)
	if err != nil || !os.SameFile(stat, again) || checks.Load() != 1 || lists.Load() != 2 {
		t.Fatal("no-op refresh replaced catalog or rechecked model", err, checks.Load(), lists.Load())
	}
	raw = append(raw, compatibleModel("gpt-6-sol"))
	report := manualRefresh(t, a)
	if checks.Load() != 2 || report["added"].(map[string]int)["codex"] != 1 || !strings.Contains(str(report["summary"]), "Reopen") {
		t.Fatal(checks.Load(), report)
	}
	raw[1]["version"] = "new"
	manualRefresh(t, a)
	if checks.Load() != 3 {
		t.Fatal("changed capability missed", checks.Load())
	}
	raw = raw[1:]
	manualRefresh(t, a)
	if checks.Load() != 3 || len(a.models.visible()) != 1 {
		t.Fatal("removal not reflected")
	}
}
func TestRefreshMergesRequestsAndRetainsSnapshotOnFailure(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	a := refreshFixture(t, func(r *http.Request) (*http.Response, error) {
		if calls.Add(1) == 1 {
			close(started)
		}
		select {
		case <-release:
		case <-r.Context().Done():
		}
		return nil, errors.New("offline")
	})
	m := compatibleModel("gpt-6-astra")
	setVerifiedModels(a, []object{m})
	a.rawModels = []object{m}
	a.rawAt = time.Now()
	id, err := a.scheduleModelRefresh(true)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("manual refresh did not bypass cache")
	}
	second, err := a.scheduleModelRefresh(true)
	if id != second || err != nil || a.modelRefreshStatus()["running"] != true {
		t.Fatal("not coalesced")
	}
	close(release)
	result := waitForReport(t, a)
	if calls.Load() != 1 || len(a.models.visible()) != 1 || !strings.Contains(str(result["summary"]), "kept") {
		t.Fatal(result)
	}
}

func TestRefreshSharesSnapshotAcrossClientsAndSkipsDisabled(t *testing.T) {
	var calls atomic.Int32
	raw := []object{workbuddyTestModel(), antigravityTestModel(), serviceTestModel("grok-4", "xAI", "/chat/completions")}
	a := refreshFixture(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/models" {
			return nil, errors.New("unexpected probe")
		}
		calls.Add(1)
		return response(200, object{"data": raw}), nil
	})
	a.state.Codex = false
	a.state.WorkBuddy = true
	a.state.Claude = true
	a.state.Antigravity = true
	a.state.Grok = true
	a.options.WorkBuddyHome = filepath.Join(a.options.Home, "wb")
	target, err := desktopFiles(claudeDesktopDirs(a.options.Home, runtime.GOOS, ""))
	if err != nil {
		t.Fatal(err)
	}
	if err = writeDesktopObject(target.Configs[0], object{}); err != nil {
		t.Fatal(err)
	}
	if err = a.applyClaudeDesktop(claude.BuildRoutes(raw[:1]), false); err != nil {
		t.Fatal(err)
	}
	report := manualRefresh(t, a)
	summary := str(report["summary"])
	if calls.Load() != 1 || strings.Contains(summary, "Codex") || strings.Contains(summary, "Could not") || !strings.Contains(summary, "Hot reload") {
		t.Fatal(calls.Load(), summary)
	}
	for _, p := range []string{a.workbuddyConfigPath(), a.antigravityConfigPath(), target.Profile} {
		b, err := os.ReadFile(p)
		if err != nil || !strings.Contains(string(b), "gemini-4-neon") && p != target.Profile {
			t.Error(p, err)
		}
	}
	before, _ := os.ReadFile(a.antigravityConfigPath())
	a.state.Antigravity = false
	gem := clone(raw[1])
	gem["id"] = "gemini-5-test"
	raw = append(raw, gem)
	report = manualRefresh(t, a)
	after, _ := os.ReadFile(a.antigravityConfigPath())
	if strings.Contains(str(report["summary"]), "Antigravity") || string(after) != string(before) || calls.Load() != 2 {
		t.Fatal(report)
	}
}
func TestRefreshScheduleAndStaleAccount(t *testing.T) {
	var calls atomic.Int32
	a := refreshFixture(t, func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		return response(200, object{"data": []object{antigravityTestModel()}}), nil
	})
	a.state.Codex = false
	a.state.Antigravity = true
	first, err := a.scheduleModelRefresh(false)
	if err != nil {
		t.Fatal(err)
	}
	waitForReport(t, a)
	second, _ := a.scheduleModelRefresh(false)
	if second != first || calls.Load() != 1 {
		t.Fatal("automatic check ran before due")
	}
	a.mu.Lock()
	if a.modelRefresh.next < time.Now().Add(5*time.Hour+59*time.Minute).Unix() {
		t.Fatal("incorrect interval")
	}
	a.modelRefresh.next = time.Now().Unix() - 1
	a.rawAt = time.Now().Add(-7 * time.Hour)
	a.mu.Unlock()
	third, _ := a.scheduleModelRefresh(false)
	waitForReport(t, a)
	if third == first || calls.Load() != 2 {
		t.Fatal("missed sleep catchup")
	}
	if err := a.disconnect(); err != nil {
		t.Fatal(err)
	}
	if a.modelRefreshStatus()["id"] != "" || controlCall(a, "/api/models/refresh", object{}).Code != 400 {
		t.Fatal("disconnected refresh")
	}
}

func TestRefreshRejectsLateAccountResults(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	a := refreshFixture(t, func(r *http.Request) (*http.Response, error) {
		close(entered)
		select {
		case <-release:
		case <-r.Context().Done():
		}
		return response(200, object{"data": []object{antigravityTestModel()}}), nil
	})
	a.state.Codex = false
	a.state.Antigravity = true
	if _, err := a.scheduleModelRefresh(true); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("refresh did not start")
	}
	if err := a.disconnect(); err != nil {
		t.Fatal(err)
	}
	close(release)
	a.wg.Wait()
	if a.modelRefreshStatus()["id"] != "" || a.rawModels != nil {
		t.Fatal("previous account result escaped")
	}
	if _, err := os.Stat(a.antigravityConfigPath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("stale profile write", err)
	}
}

func TestAutomaticRefreshRetainsNewNamesForManualReport(t *testing.T) {
	var probes atomic.Int32
	raw := []object{compatibleModel("gpt-6-sol")}
	a := refreshFixture(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/models" {
			return response(200, object{"data": raw}), nil
		}
		probes.Add(1)
		return successfulProbe(), nil
	})
	manualRefresh(t, a)
	raw = append(raw, compatibleModel("gpt-7-astra"))
	a.mu.Lock()
	a.modelRefresh.next = time.Now().Unix() - 1
	a.mu.Unlock()
	if _, err := a.scheduleModelRefresh(false); err != nil {
		t.Fatal(err)
	}
	report := waitForReport(t, a)
	if report["added"].(map[string]int)["codex"] != 1 {
		t.Fatal(report)
	}
	first := manualRefresh(t, a)
	if !strings.Contains(str(first["summary"]), "gpt-7-astra") {
		t.Fatal(first)
	}
	if second := manualRefresh(t, a); strings.Contains(str(second["summary"]), "new)") || probes.Load() != 2 {
		t.Fatal(second, probes.Load())
	}
}

func TestRefreshKeepsWorkingPickerWhenDiscoveryIsEmpty(t *testing.T) {
	a := refreshFixture(t, func(r *http.Request) (*http.Response, error) {
		return response(200, object{"data": []any{}}), nil
	})
	a.rawModels = []object{compatibleModel("gpt-test")}
	setVerifiedModels(a, a.rawModels)
	report := manualRefresh(t, a)
	if !strings.Contains(str(report["summary"]), "kept") || len(a.rawModels) != 1 || len(a.models.visible()) != 1 {
		t.Fatal(report)
	}
}

func TestRefreshRetriesUnverifiedModelsWithoutRecheckingVerified(t *testing.T) {
	var checks atomic.Int32
	a := refreshFixture(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/models" {
			return response(200, object{"data": []object{compatibleModel("gpt-test")}}), nil
		}
		if checks.Add(1) == 1 {
			return nil, errors.New("temporary failure")
		}
		return successfulProbe(), nil
	})
	if first := manualRefresh(t, a); !strings.Contains(str(first["summary"]), "unverified") || len(a.models.visible()) != 0 {
		t.Fatal(first)
	}
	manualRefresh(t, a)
	manualRefresh(t, a)
	if checks.Load() != 2 || len(a.models.visible()) != 1 {
		t.Fatal("incorrect retry count", checks.Load())
	}
}

func TestRefreshDoesNotSilentlyCreateGrokDesktopProfile(t *testing.T) {
	a := refreshFixture(t, func(r *http.Request) (*http.Response, error) {
		return response(200, object{"data": []object{serviceTestModel("grok-4", "xAI", "/chat/completions")}}), nil
	})
	a.state.Codex = false
	a.state.Grok = true
	report := manualRefresh(t, a)
	if !strings.Contains(str(report["summary"]), "On next launch") {
		t.Fatal(report)
	}
	for _, path := range []string{"grok-desktop", "grok-build-desktop"} {
		if _, err := os.Stat(a.path(path)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("unexpected profile", err)
		}
	}
}
