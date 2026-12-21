package bridge

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/wxbbb42/Copilot-Proxy-App/internal/copilot"
)

func (a *App) github(ctx context.Context, path, token string) (int, object, error) {
	h := copilot.Headers("")
	h.Set("X-GitHub-Api-Version", "2022-11-28")
	h.Set("Authorization", "token "+token)
	response, err := a.request(ctx, "GET", "https://api.github.com"+path, nil, h)
	if err != nil {
		return 0, nil, err
	}
	status := response.StatusCode
	b, err := copilot.ReadResponse(response, 4<<20)
	if err != nil {
		return status, nil, err
	}
	var value object
	if err = json.Unmarshal(b, &value); err != nil {
		return status, nil, fmt.Errorf("GitHub returned invalid JSON (%d)", status)
	}
	return status, value, nil
}
func (a *App) ensureToken(ctx context.Context) (string, error) {
	a.tokenMu.Lock()
	defer a.tokenMu.Unlock()
	a.mu.RLock()
	account, gen, bearer, expiry := a.state.Token, a.accountGeneration, a.bearer, a.expiry
	a.mu.RUnlock()
	if account == "" {
		return "", errors.New("GitHub account is not connected")
	}
	if bearer != "" && float64(time.Now().Unix()) < expiry-120 {
		return bearer, nil
	}
	bounded, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	status, value, err := a.github(bounded, "/copilot_internal/v2/token", account)
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if gen != a.accountGeneration || account != a.state.Token {
		return "", errors.New("GitHub account changed during token refresh")
	}
	if status != 200 || str(value["token"]) == "" {
		a.bearer = ""
		a.expiry = 0
		if status == 401 || status == 403 {
			// The action queue restores configs; it cannot run while holding the token lock.
			go func() {
				a.actions.Lock()
				defer a.actions.Unlock()
				a.mu.RLock()
				same := a.accountGeneration == gen && a.state.Token == account && !a.passiveSession
				a.mu.RUnlock()
				if same && a.ctx.Err() == nil {
					a.report(a.disconnect())
				}
			}()
		}
		return "", fmt.Errorf("Copilot token rejected (%d)", status)
	}
	a.bearer = str(value["token"])
	a.expiry = number(value["expires_at"])
	return a.bearer, nil
}
func (a *App) invalidateToken(token string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.bearer == token {
		a.bearer = ""
		a.expiry = 0
	}
}
func (a *App) validateToken(ctx context.Context, token, method string) (object, error) {
	bounded, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	status, who, err := a.github(bounded, "/user", token)
	if err != nil {
		return object{"ok": false, "reason": "network"}, err
	}
	if status == 401 {
		return object{"ok": false, "reason": "invalid_token"}, nil
	}
	if status != 200 || str(who["login"]) == "" {
		return object{"ok": false, "reason": "github_error"}, fmt.Errorf("GitHub returned %d", status)
	}
	status, value, err := a.github(bounded, "/copilot_internal/v2/token", token)
	if err != nil {
		return object{"ok": false, "reason": "network"}, err
	}
	if status == 401 || status == 403 {
		return object{"ok": false, "reason": "no_copilot", "login": who["login"]}, nil
	}
	if status != 200 || str(value["token"]) == "" {
		return object{"ok": false, "reason": "github_error"}, fmt.Errorf("Copilot returned %d", status)
	}
	a.models.pause()
	a.mu.Lock()
	// New bridges are opt-in: upgrading/logging in must not silently take over
	// the user's already signed-in Antigravity or WorkBuddy installation.
	antigravity, workbuddy := a.state.Antigravity, a.state.WorkBuddy
	a.state = session{Token: token, Username: str(who["login"]), Codex: true, Claude: true, Grok: true, GrokRevision: rand.Text(), Antigravity: antigravity, WorkBuddy: workbuddy, Method: method}
	a.bearer = str(value["token"])
	a.expiry = number(value["expires_at"])
	a.rawModels = nil
	a.rawAt = time.Time{}
	a.usage = nil
	a.usageAt = time.Time{}
	a.meter.Flush()
	a.meter = a.meterFor(a.state)
	a.accountGeneration++
	a.modelRefresh = refreshState{}
	a.resetImagesLocked()
	a.resetServiceLocked("claude")
	a.resetServiceLocked("grok")
	a.resetServiceLocked("antigravity")
	a.resetServiceLocked("workbuddy")
	a.mu.Unlock()
	a.models.setAccount(token)
	if err = a.saveSession(); err != nil {
		return nil, err
	}
	// Each enabled bridge owns separate files. An invalid configuration for
	// one client must not leave another client's newly enabled profile missing.
	var workbuddyErr error
	if workbuddy {
		workbuddyErr = a.injectWorkBuddy(a.ctx)
	}
	if err = errors.Join(a.injectClaude(), a.injectAntigravity(a.ctx), workbuddyErr, a.injectCodex(), a.prepareGrok()); err != nil {
		return nil, err
	}
	return object{"ok": true, "username": who["login"]}, nil
}
func (a *App) device(ctx context.Context, path, body string) (object, error) {
	bounded, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	h := copilot.Headers("")
	h.Set("Content-Type", "application/x-www-form-urlencoded")
	r, err := a.request(bounded, "POST", "https://github.com"+path, []byte(body), h)
	if err != nil {
		return nil, err
	}
	b, err := copilot.ReadResponse(r, 1<<20)
	if err != nil {
		return nil, err
	}
	var value object
	if err = json.Unmarshal(b, &value); err != nil {
		return nil, err
	}
	if r.StatusCode != 200 {
		return nil, fmt.Errorf("GitHub device flow returned %d", r.StatusCode)
	}
	return value, nil
}
func urlEncode(value string) string { return url.QueryEscape(value) }
