package bridge

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"

	configfile "github.com/wxbbb42/Copilot-Proxy-App/internal/config"
)

// Only local reads/migration determine first-screen readiness. Missing or
// malformed session data is a known signed-out state, never endless loading.
func (a *App) readStartupSession() (session, error) {
	legacy := filepath.Join(a.options.Home, ".codex", "ccb-session.json")
	data, err := configfile.ReadOptional(a.path("session.json"))
	if err == nil && data == nil {
		data, err = configfile.ReadOptional(legacy)
		if err == nil && data != nil {
			err = configfile.WriteAtomic(a.path("session.json"), data)
			if err == nil {
				err = configfile.RemoveOptional(legacy)
			}
		}
	}
	if err != nil {
		return session{}, err
	}
	if data == nil {
		return session{}, nil
	}
	var saved session
	if err = json.Unmarshal(data, &saved); err != nil {
		return session{}, err
	}
	if saved.Token == "" {
		return session{}, nil
	}
	var fields object
	_ = json.Unmarshal(data, &fields)
	if _, ok := fields["codexEnabled"]; !ok {
		saved.Codex = fields["bridgeEnabled"] != false
	}
	if _, ok := fields["grokEnabled"]; !ok {
		saved.Grok = true
	}
	if saved.GrokRevision == "" {
		saved.GrokRevision = rand.Text()
	}
	if saved.Method != "token" {
		saved.Method = "device"
	}
	return saved, nil
}
func (a *App) snapshot() session  { a.mu.RLock(); defer a.mu.RUnlock(); return a.state }
func (a *App) saveSession() error { return configfile.WriteJSON(a.path("session.json"), a.snapshot()) }
func (a *App) disconnect() error {
	a.mu.RLock()
	passive := a.passiveSession
	a.mu.RUnlock()
	if passive {
		return errors.New("Standalone gateways do not own the desktop account or client configuration")
	}
	state := a.snapshot()
	// Track partial success so a retry only restores the remaining clients.
	var failed []string
	for _, step := range []struct {
		id, name string
		restore  func() error
	}{
		{"codex", "Codex", a.restoreCodex}, {"claude", "Claude", a.restoreClaude},
		{"antigravity", "Antigravity", a.restoreAntigravity}, {"workbuddy", "WorkBuddy", a.restoreWorkBuddy},
	} {
		if !state.enabled(step.id) {
			continue
		}
		if err := step.restore(); err != nil {
			failed = append(failed, step.name)
			continue
		}
		a.mu.Lock()
		switch step.id {
		case "codex":
			a.state.Codex = false
			a.resetImagesLocked()
		case "claude":
			a.state.Claude = false
		case "antigravity":
			a.state.Antigravity = false
		case "workbuddy":
			a.state.WorkBuddy = false
		}
		if step.id != "codex" {
			a.resetServiceLocked(step.id)
		}
		a.mu.Unlock()
	}
	if len(failed) > 0 {
		message := "Still connected. Could not restore " + strings.Join(failed, ", ") + ". Other restored bridges are paused. Retry Disconnect after checking the affected settings."
		if err := a.saveSession(); err != nil {
			message += " Could not save the new switch states."
		}
		return errors.New(message)
	}
	a.mu.Lock()
	a.state = session{Method: state.Method}
	a.bearer = ""
	a.expiry = 0
	a.rawModels = nil
	a.usage = nil
	a.lastEffort = nil
	a.meter.Flush()
	a.meter = nil
	a.accountGeneration++
	a.modelRefresh = refreshState{}
	a.resetImagesLocked()
	a.resetServiceLocked("claude")
	a.resetServiceLocked("grok")
	a.resetServiceLocked("antigravity")
	a.resetServiceLocked("workbuddy")
	a.mu.Unlock()
	a.models.setAccount("")
	return errors.Join(configfile.RemoveOptional(a.path("session.json")), configfile.RemoveOptional(filepath.Join(a.options.Home, ".codex", "ccb-session.json")))
}
