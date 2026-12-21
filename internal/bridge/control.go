package bridge

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/wxbbb42/Copilot-Proxy-App/internal/brand"

	configfile "github.com/wxbbb42/Copilot-Proxy-App/internal/config"
	"github.com/wxbbb42/Copilot-Proxy-App/internal/providers"
)

func respond(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("Response write: %v", err)
	}
}

// Status is a local snapshot. The first frame must not wait on GitHub usage;
// refresh it in the background with at most one request per account/cache age.
func (a *App) control(w http.ResponseWriter, r *http.Request) {
	w.Header().Set(brand.NativeHeader, "1")
	w.Header().Set(brand.LegacyNativeHeader, "1")
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if subtle.ConstantTimeCompare([]byte(token), []byte(a.options.ControlToken)) != 1 {
		respond(w, 401, object{"error": "Native app authorization required"})
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != a.ControlURL() {
		respond(w, 403, object{"error": "Foreign origin rejected"})
		return
	}
	if r.Method == "GET" {
		switch r.URL.Path {
		case "/api/settings":
			a.mu.RLock()
			settings, errText := a.settings, a.settingsError
			a.mu.RUnlock()
			respond(w, 200, object{"startAtLogin": settings.StartAtLogin, "closeToTray": settings.CloseToTray, "error": errText})
		case "/api/status":
			a.mu.RLock()
			s := a.state
			status := object{"ready": a.stateReady, "initializing": !a.stateReady, "version": a.options.Version, "releaseDate": a.options.ReleaseDate, "error": a.lastError, "lastEffort": a.lastEffort, "usage": a.usage, "appearance": a.appearance}
			if a.stateReady {
				status["connected"] = s.Token != ""
				status["imageSummary"] = a.imageSummary
				status["username"] = s.Username
				status["authMethod"] = s.Method
				status["codexEnabled"] = s.Codex
				status["claudeEnabled"] = s.Claude
				status["grokEnabled"] = s.Grok
				status["antigravityEnabled"] = s.Antigravity
				status["workbuddyEnabled"] = s.WorkBuddy
			}
			a.mu.RUnlock()
			a.scheduleUsageRefresh()
			status["desktopLaunchSupported"] = true
			status["claudeDesktopLaunchSupported"] = true
			status["grokDesktopLaunchSupported"] = grokDesktopSupported()
			status["antigravityDesktopLaunchSupported"] = true
			status["workbuddyDesktopLaunchSupported"] = workbuddyDesktopSupported()
			status["codexModels"] = a.models.status()
			status["modelRefresh"] = a.modelRefreshStatus()
			respond(w, 200, status)
		default:
			respond(w, 404, object{"error": "Not found"})
		}
		return
	}
	if r.Method != "POST" {
		respond(w, 405, object{"error": "POST required"})
		return
	}
	if r.URL.Path == "/api/models/refresh" {
		id, err := a.scheduleModelRefresh(true)
		if err != nil {
			respond(w, 400, object{"error": err.Error()})
			return
		}
		respond(w, 200, object{"id": id})
		return
	}
	if r.URL.Path == "/api/quit" {
		respond(w, 200, object{"ok": true})
		if flush, ok := w.(http.Flusher); ok {
			flush.Flush()
		}
		go a.Stop()
		return
	}
	a.actions.Lock()
	defer a.actions.Unlock()
	if a.ctx.Err() != nil {
		respond(w, 503, object{"error": "Bifröst is shutting down"})
		return
	}
	var result any = object{"ok": true}
	var err error
	switch r.URL.Path {
	case "/api/appearance":
		var value object
		value, err = readObject(r.Body, 4096)
		if err == nil {
			mode := str(value["appearance"])
			if !contains([]string{"system", "light", "dark"}, mode) {
				err = errors.New("invalid appearance")
			} else {
				err = configfile.WriteJSON(a.path("appearance.json"), mode)
				if err == nil {
					a.mu.Lock()
					a.appearance = mode
					a.mu.Unlock()
					result = object{"appearance": mode}
				}
			}
		}
	case "/api/settings":
		var patch object
		patch, err = readObject(r.Body, 4096)
		if err == nil {
			err = a.saveSettings(patch)
		}
		if err != nil {
			a.mu.Lock()
			a.settingsError = err.Error()
			a.mu.Unlock()
		}
		result = a.Settings()
	case "/api/token-login":
		var body object
		body, err = readObject(r.Body, 8192)
		if err == nil {
			token := strings.TrimSpace(str(body["token"]))
			if token == "" {
				result = object{"ok": false, "reason": "invalid_token"}
			} else {
				result, err = a.validateToken(r.Context(), token, "token")
			}
		}
	case "/api/start":
		result, err = a.device(r.Context(), "/login/device/code", "client_id=Iv1.b507a08c87ecfe98&scope=read%3Auser")
	case "/api/poll":
		var body, value object
		body, err = readObject(r.Body, 8192)
		if err == nil {
			value, err = a.device(r.Context(), "/login/oauth/access_token", "client_id=Iv1.b507a08c87ecfe98&device_code="+urlEncode(str(body["device_code"]))+"&grant_type=urn%3Aietf%3Aparams%3Aoauth%3Agrant-type%3Adevice_code")
		}
		if err == nil {
			if token := str(value["access_token"]); token != "" {
				result, err = a.validateToken(r.Context(), token, "device")
			} else {
				result = object{"pending": true, "error": value["error"]}
			}
		}
	case "/api/disconnect":
		err = a.disconnect()
	default:
		p, ok := providers.ForAction(r.URL.Path)
		if !ok {
			respond(w, 404, object{"error": "Not found"})
			return
		}
		result, err = a.providerAction(p, r)
	}
	if err != nil {
		a.report(err)
		respond(w, 400, object{"error": err.Error()})
		return
	}
	a.mu.Lock()
	a.lastError = ""
	a.mu.Unlock()
	respond(w, 200, result)
}
