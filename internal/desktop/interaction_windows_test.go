//go:build windows

package desktop

import (
	"strings"
	"testing"
)

func TestAboutTextOwnsRemovedMainWindowMetadata(t *testing.T) {
	got := aboutText("3.1.1", "2026-12-09")
	for _, want := range []string{"Bifröst v3.1.1", "Released 2026-12-09", "Original work by xjin6", "https://github.com/wxbbb42/Copilot-Proxy-App"} {
		if !strings.Contains(got, want) {
			t.Fatalf("About text missing %q: %q", want, got)
		}
	}
	if empty := aboutText("", ""); strings.Contains(empty, " v") || !strings.HasPrefix(empty, "Bifröst\r\n") {
		t.Fatal("empty About metadata produced a fake version", empty)
	}
}

func TestAboutMetadataFallsBackBeforeFirstReadyStatus(t *testing.T) {
	w := &Window{}
	w.captureAboutMetadata(map[string]any{"version": "3.1.2", "releaseDate": "2026-12-09"})
	if w.aboutVersion != "3.1.2" || w.aboutReleaseDate != "2026-12-09" {
		t.Fatal("startup status did not seed About fallback", w.aboutVersion, w.aboutReleaseDate)
	}
	w.captureAboutMetadata(map[string]any{"version": "", "releaseDate": ""})
	if w.aboutVersion != "3.1.2" || w.aboutReleaseDate != "2026-12-09" {
		t.Fatal("empty status erased About fallback")
	}
}

func TestProviderLaunchStateStaysOnItsRow(t *testing.T) {
	w := &Window{status: map[string]any{"claudeEnabled": true, "codexEnabled": false}}
	if label, kind := w.bridgeRowState(0); label != "Active" || kind != "active" {
		t.Fatal(label, kind)
	}
	w.busy, w.pendingLaunchID = true, idOpenClaude
	if label, kind := w.bridgeRowState(0); label != "Opening…" || kind != "opening" {
		t.Fatal(label, kind)
	}
	w.busy, w.pendingLaunchID, w.launchErrorID = false, 0, idOpenClaude
	if label, kind := w.bridgeRowState(0); label != "Open failed" || kind != "error" {
		t.Fatal(label, kind)
	}
	w.launchErrorID, w.launchRestartID = 0, idOpenClaude
	if label, kind := w.bridgeRowState(0); label != "Restart required" || kind != "error" {
		t.Fatal(label, kind)
	}
	if label, kind := w.bridgeRowState(1); label != "Paused" || kind != "paused" {
		t.Fatal(label, kind)
	}
}

func TestProviderAccessibleLabelIncludesInlineStatus(t *testing.T) {
	if got := bridgeAccessibleLabel("Claude", "Opening…"); got != "Claude, Opening" {
		t.Fatal(got)
	}
	if got := bridgeAccessibleLabel("Grok", "Open failed"); got != "Grok, Open failed" {
		t.Fatal(got)
	}
}

func TestEveryProviderLauncherRequiresItsEnabledBridge(t *testing.T) {
	status := map[string]any{"connected": true}
	for _, row := range dashboardBridges {
		status[row.Support] = true
		status[row.Enabled()] = false
	}
	w := &Window{status: status}
	for _, row := range dashboardBridges {
		if w.bridgeLauncherEnabled(row.openID) {
			t.Fatalf("%s launcher stayed active while its bridge was off", row.Name)
		}
		status[row.Enabled()] = true
		if !w.bridgeLauncherEnabled(row.openID) {
			t.Fatalf("%s launcher did not activate with its bridge and desktop support enabled", row.Name)
		}
		status[row.Support] = false
		if w.bridgeLauncherEnabled(row.openID) {
			t.Fatalf("%s launcher ignored missing desktop support", row.Name)
		}
		status[row.Support] = true
		status[row.Enabled()] = false
	}
	status["connected"] = false
	for _, row := range dashboardBridges {
		status[row.Enabled()] = true
		if w.bridgeLauncherEnabled(row.openID) {
			t.Fatalf("%s launcher ignored the disconnected account state", row.Name)
		}
	}
	if w.bridgeLauncherEnabled(-1) {
		t.Fatal("unknown launcher was treated as available")
	}
}

func TestFocusRingRequiresKeyboardNavigationModality(t *testing.T) {
	for _, key := range []uintptr{0x09, 0x0d, 0x20, 0x25, 0x26, 0x27, 0x28} {
		if !keyboardNavigationMessage(0x100, key) {
			t.Fatalf("keyboard navigation key %#x did not restore focus modality", key)
		}
	}
	if keyboardNavigationMessage(0x100, 'A') || keyboardNavigationMessage(0x201, 0x09) {
		t.Fatal("ordinary typing or mouse input enabled keyboard focus rings")
	}
	if keyboardFocusRingVisible(false, 10, 10, true, false) {
		t.Fatal("mouse focus displayed a ring")
	}
	if !keyboardFocusRingVisible(true, 10, 10, true, false) {
		t.Fatal("keyboard focus lost its ring")
	}
	if keyboardFocusRingVisible(true, 10, 11, true, false) || keyboardFocusRingVisible(true, 10, 10, false, false) || keyboardFocusRingVisible(true, 10, 10, true, true) {
		t.Fatal("focus ring ignored target, enabled, or system cue state")
	}
}

func TestDisconnectKeepsDangerSemanticsWithoutBrightFullBorder(t *testing.T) {
	fill, border := disconnectAlphas(0, false)
	if fill != 0 || border != 0 {
		t.Fatal("default Disconnect is too strong", fill, border)
	}
	fill, border = disconnectAlphas(1, false)
	if fill != .09 || border != .24 {
		t.Fatal("hover Disconnect is too strong", fill, border)
	}
	fill, border = disconnectAlphas(1, true)
	if fill != 0 || border != 1 {
		t.Fatal("High Contrast lost its full semantic edge", fill, border)
	}
}

func TestRefreshStatusIsScopedToManualAction(t *testing.T) {
	w := &Window{status: map[string]any{"connected": true, "modelRefresh": map[string]any{"id": "r1", "running": true}}}
	if !w.checkingModels() {
		t.Fatal("automatic refresh did not disable a duplicate request")
	}
	w.pendingModelRefresh = "r1"
	w.receiveModelReport()
	if w.pendingModelRefresh == "" {
		t.Fatal("premature report")
	}
	w.status["modelRefresh"] = map[string]any{"id": "r2", "running": false}
	w.receiveModelReport()
	if w.checkingModels() {
		t.Fatal("obsolete refresh survived account switch")
	}
}

func TestInsightsAndLiveLabels(t *testing.T) {
	w := &Window{view: "connected", status: map[string]any{"connected": true, "claudeEnabled": true, "activity": map[string]any{
		"labels": map[string]any{"claude": "Thinking · 6s"}, "Today": map[string]any{"Requests": float64(2)}, "Week": map[string]any{"Requests": float64(9)}}}}
	if label, kind := w.bridgeRowState(0); kind != "live" || label != "Thinking · 6s" {
		t.Fatal(label, kind)
	}
	if metric(w.report()["Requests"]) != 2 {
		t.Fatal("today")
	}
	w.weekly = true
	if metric(w.report()["Requests"]) != 9 {
		t.Fatal("week")
	}
	w.status["claudeEnabled"] = false
	if label, _ := w.bridgeRowState(0); label != "Paused" {
		t.Fatal(label)
	}
}

func TestExperienceNavigationAndFailureRecovery(t *testing.T) {
	w := isolatedPaintWindow(t, 96)
	w.view = "connected"
	w.status = map[string]any{"connected": true, "claudeEnabled": true, "activity": map[string]any{"unsaved": true, "labels": map[string]any{"claude": "2 live · Rate limited"}}}
	w.render()
	if w.control(idMore) == 0 || w.storageWarning() == "" {
		t.Fatal("no fallback entry or storage notice")
	}
	if _, kind := w.bridgeRowState(0); kind != "error" {
		t.Fatal("concurrent 429 hidden")
	}
	w.command(idInsights)
	w.command(idWeek)
	if !w.weekly || w.view != "insights" {
		t.Fatal("period")
	}
	w.command(idSettings)
	if !w.shortcut(0x1b) || w.view != "insights" || !w.weekly {
		t.Fatal("settings lost source view")
	}
	if !w.shortcut(0x1b) || w.view != "connected" {
		t.Fatal("back to dashboard")
	}
	w.status = map[string]any{"connected": false}
	w.view = "device"
	w.device = "synthetic"
	w.code = "test"
	w.endDevice("Code expired")
	if w.view != "idle" || w.device != "" || w.code != "" {
		t.Fatal("expired code retained")
	}
	w.view = "token"
	w.accept(event{path: "/api/token-login", value: map[string]any{"reason": "network"}})
	if w.tokenInvalid {
		t.Fatal("network error invalidated a token")
	}
}
