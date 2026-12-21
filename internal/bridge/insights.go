package bridge

import (
	"context"
	"net/http"
	"net/http/httptrace"
	"strings"

	"github.com/wxbbb42/Copilot-Proxy-App/internal/activity"
	catalog "github.com/wxbbb42/Copilot-Proxy-App/internal/models"
)

// Swap meters with the login. Old requests keep their original meter.
// The filename never includes the login or access token.
func (a *App) meterFor(s session) *activity.Meter {
	if s.Token == "" {
		return nil
	}
	path := ""
	if s.Username != "" {
		path = a.path("usage-" + catalog.Digest(strings.ToLower(s.Username))[:24] + ".json")
	}
	return activity.New(path)
}

func (a *App) tracked(client string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Exclude administrative requests, model lists and local token estimates.
		if r.Method != "POST" || strings.HasSuffix(r.URL.Path, "count_tokens") || strings.HasSuffix(r.URL.Path, ":countTokens") {
			next(w, r)
			return
		}
		if !a.admission.enter(client) {
			respond(w, 503, object{"error": object{"type": "service_unavailable", "message": "Bifröst is pausing or waiting to quit. Retry after the bridge resumes."}})
			return
		}
		defer a.admission.leave(client)
		a.mu.RLock()
		m := a.meter
		a.mu.RUnlock()
		m.Track(client, w, r, next)
	}
}
func (a *App) flushInsights() {
	a.mu.RLock()
	m := a.meter
	a.mu.RUnlock()
	m.Flush()
}

func traceInference(ctx context.Context) context.Context {
	activity.Sending(ctx)
	return httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{WroteRequest: func(info httptrace.WroteRequestInfo) {
		if info.Err == nil {
			activity.Waiting(ctx)
		}
	}})
}

func activityContext(ctx context.Context, model string) context.Context {
	activity.Model(ctx, model)
	return ctx
}
