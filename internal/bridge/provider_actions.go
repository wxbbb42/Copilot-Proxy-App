package bridge

import (
	"crypto/rand"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/wxbbb42/Copilot-Proxy-App/internal/providers"
)

// The control handler serializes actions, including persistence and rollback.
func (a *App) providerAction(p providers.Provider, r *http.Request) (any, error) {
	var result any
	var err error
	switch r.URL.Path {
	case p.Open():
		body, e := io.ReadAll(io.LimitReader(r.Body, 1025))
		if e != nil || len(body) > 1024 || (strings.TrimSpace(string(body)) != "" && strings.TrimSpace(string(body)) != "{}") {
			err = errors.New("desktop launch requires an empty request")
		} else {
			result, err = a.openDesktop(r.Context(), p.ID)
		}
	case "/api/toggle-antigravity", "/api/toggle-workbuddy":
		return a.toggleManaged(p)
	case "/api/toggle-grok":
		state := a.snapshot()
		if state.Token == "" {
			err = errors.New("not connected")
			break
		}
		a.mu.Lock()
		a.state.Grok = !state.Grok
		a.state.GrokRevision = rand.Text()
		a.resetServiceLocked("grok")
		a.mu.Unlock()
		err = a.saveSession()
		if err != nil {
			a.mu.Lock()
			a.state = state
			a.mu.Unlock()
		}
		result = object{"grokEnabled": a.snapshot().Grok}
	case "/api/toggle-codex", "/api/toggle-claude":
		state := a.snapshot()
		if state.Token == "" {
			err = errors.New("not connected")
			break
		}
		codex := r.URL.Path == "/api/toggle-codex"
		enabled := !state.Claude
		if codex {
			enabled = !state.Codex
		}
		a.mu.Lock()
		if codex {
			a.state.Codex = enabled
			a.resetImagesLocked()
		} else {
			a.state.Claude = enabled
			a.resetServiceLocked("claude")
		}
		a.mu.Unlock()
		if codex {
			if enabled {
				err = a.injectCodex()
			} else {
				err = a.restoreCodex()
			}
		} else {
			if enabled {
				err = a.injectClaude()
			} else {
				err = a.restoreClaude()
			}
		}
		if err != nil {
			a.mu.Lock()
			if codex {
				a.state.Codex = state.Codex
			} else {
				a.state.Claude = state.Claude
			}
			a.mu.Unlock()
		} else {
			err = a.saveSession()
		}
		result = object{"codexEnabled": a.snapshot().Codex, "claudeEnabled": a.snapshot().Claude}
	default:
		return nil, errors.New("unsupported provider action")
	}
	return result, err
}

// These gateways apply the profile before committing the session. On failure,
// restore the previous service context and compensate the profile operation.
func (a *App) toggleManaged(p providers.Provider) (object, error) {
	state := a.snapshot()
	if state.Token == "" {
		return nil, errors.New("not connected")
	}
	field, old, inject, restore := &a.state.Antigravity, state.Antigravity, a.injectAntigravity, a.restoreAntigravity
	if p.ID == "workbuddy" {
		field, old, inject, restore = &a.state.WorkBuddy, state.WorkBuddy, a.injectWorkBuddy, a.restoreWorkBuddy
	}
	apply := func(enabled bool) error {
		a.mu.Lock()
		*field = enabled
		a.resetServiceLocked(p.ID)
		a.mu.Unlock()
		if enabled {
			return inject(a.ctx)
		}
		return restore()
	}
	err := apply(!old)
	if err == nil {
		err = a.saveSession()
	}
	if err != nil {
		return nil, errors.Join(err, apply(old))
	}
	return object{p.Enabled(): !old}, nil
}
