package bridge

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	agymodel "github.com/wxbbb42/Copilot-Proxy-App/internal/providers/antigravity"
)

func (a *App) antigravityBase() string {
	return fmt.Sprintf("http://127.0.0.1:%d", a.options.Ports.Antigravity)
}

// Only the child gets these settings. In particular, AICode, account services
// and Remote Control keep their native endpoints and Google policy checks.
func (a *App) googleLaunchOverrides() (map[string]string, error) {
	if !a.googleProfile {
		return nil, nil
	}
	key, err := a.localGatewayKey("antigravity-gateway.key", true)
	if err != nil {
		return nil, err
	}
	base := a.antigravityBase()
	return map[string]string{"CLOUD_CODE_URL": base, "GOOGLE_GEMINI_BASE_URL": base, "GEMINI_API_KEY": key}, nil
}

func (a *App) googleModelSettings(live object, models []agymodel.Model) (object, error) {
	custom := obj(live["customModelsConfig"])
	if v, ok := live["customModelsConfig"]; ok && custom == nil && v != nil {
		return nil, errors.New("unexpected Antigravity customModelsConfig")
	}
	if custom == nil {
		custom = object{}
	} else {
		custom = clone(custom)
	}
	prefix := "gemini-api://" + a.antigravityBase() + "/models/"
	kept := []any{}
	if v := custom["customModels"]; v != nil && arr(v) == nil {
		return nil, errors.New("unexpected Antigravity customModels")
	}
	for _, entry := range arr(custom["customModels"]) {
		m := obj(entry)
		if strings.HasPrefix(str(m["modelName"]), prefix) && strings.HasSuffix(str(m["label"]), " · Copilot") {
			continue
		}
		kept = append(kept, entry)
	}
	for _, m := range models {
		if len(kept) >= 32 {
			break
		}
		kept = append(kept, object{"modelName": prefix + m.ID, "label": m.Name + " · Copilot"})
	}
	custom["customModels"] = kept
	return custom, nil
}

func (a *App) serveAntigravity(w http.ResponseWriter, r *http.Request) {
	if a.googleProfile && (strings.HasPrefix(r.URL.Path, "/v1internal:") || strings.HasPrefix(r.URL.Path, "/v1internal/")) {
		a.cloudCode(w, r)
		return
	}
	if a.googleProfile {
		// CLI versions can expand the complete local model URI inside a Gemini path.
		path := r.URL.Path
		for _, prefix := range []string{"/models/", "/v1/models/", "/v1beta/models/"} {
			if strings.HasPrefix(path, prefix) {
				id := strings.TrimPrefix(path, prefix)
				id = strings.TrimPrefix(id, a.antigravityBase()+"/models/")
				r = r.Clone(r.Context())
				r.URL.Path = "/v1beta/models/" + id
				break
			}
		}
	}
	a.tracked("antigravity", a.antigravityGateway)(w, r)
}

// Cloud Code uses the Google client's own authentication, exclusively to a
// fixed HTTPS origin. Only the model list is read. All native inference and
// account responses retain their original status, including throttling.
// The separate Gemini API adapter always builds fresh Copilot headers.
func (a *App) cloudCode(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Origin") != "" || r.URL.IsAbs() || strings.Contains(r.URL.Path, "..") || strings.ContainsAny(r.URL.Path, "\\?#") || (r.Method != "GET" && r.Method != "POST") {
		http.Error(w, "Invalid Cloud Code request", 403)
		return
	}
	state := a.snapshot()
	if !state.Antigravity || state.Token == "" {
		http.Error(w, "Bridge disabled", 401)
		return
	}
	ctx, cancel, stale := a.bindSession(r.Context(), "antigravity")
	defer cancel()
	ctx, timeout := context.WithTimeout(ctx, 10*time.Minute)
	defer timeout()
	local, err := a.localGatewayKey("antigravity-gateway.key", true)
	auth := r.Header.Get("Authorization")
	if err != nil || strings.Contains(r.URL.Path, local) || !strings.HasPrefix(auth, "Bearer ") || len(auth) <= 7 || strings.Contains(auth, local) || strings.Contains(r.URL.Query().Encode(), local) || r.URL.Query().Has("key") {
		http.Error(w, "Google authorization required", 401)
		return
	}
	const host = "https://daily-cloudcode-pa.googleapis.com"
	req, err := http.NewRequestWithContext(ctx, r.Method, host+r.URL.RequestURI(), r.Body)
	if err != nil {
		http.Error(w, "Invalid request", 400)
		return
	}
	if req.URL.Host != "daily-cloudcode-pa.googleapis.com" || req.URL.User != nil {
		http.Error(w, "Invalid destination", 400)
		return
	}
	req.ContentLength = r.ContentLength
	for _, k := range []string{"Authorization", "Content-Type", "Content-Encoding", "Accept", "User-Agent", "X-Goog-User-Project", "X-Goog-Api-Client", "X-Goog-Request-Params", "X-Client-Data", "X-Goog-Api-Version"} {
		if v := r.Header.Get(k); v != "" && !strings.Contains(v, local) {
			req.Header.Set(k, v)
		}
	}
	req.Header.Set("Accept-Encoding", "identity")
	client := *a.client
	client.Jar = nil
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		http.Error(w, "Cloud Code connection failed", 502)
		return
	}
	defer resp.Body.Close()
	if stale() || ctx.Err() != nil || a.snapshot().Token != state.Token {
		http.Error(w, "Bridge session changed", 401)
		return
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		http.Error(w, "Cloud Code redirect refused", 502)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	for _, h := range []string{"Content-Type", "Content-Encoding", "Retry-After"} {
		if v := resp.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	if r.Method == "POST" && r.URL.Path == "/v1internal:fetchAvailableModels" && resp.StatusCode == 200 {
		var body io.Reader = resp.Body
		switch strings.ToLower(resp.Header.Get("Content-Encoding")) {
		case "", "identity":
		case "gzip":
			z, e := gzip.NewReader(resp.Body)
			if e != nil {
				w.Header().Del("Content-Encoding")
				http.Error(w, "Invalid compressed model catalog", 502)
				return
			}
			defer z.Close()
			body = z
			w.Header().Del("Content-Encoding")
		default:
			w.Header().Del("Content-Encoding")
			http.Error(w, "Unsupported catalog encoding", 502)
			return
		}
		const max = 16 << 20
		data, err := io.ReadAll(io.LimitReader(body, max+1))
		if err != nil || len(data) > max {
			http.Error(w, "Invalid model catalog", 502)
			return
		}
		if doc, err := readObject(bytes.NewReader(data), max); err == nil {
			raw, err := a.discoverStrict(ctx, false)
			if stale() || ctx.Err() != nil || a.snapshot().Token != state.Token {
				http.Error(w, "Bridge session changed", 401)
				return
			}
			if err == nil && agymodel.AddCloudModels(doc, agymodel.Models(raw)) > 0 {
				data = jsonBytes(doc)
			}
		}
		w.Write(data)
		return
	}
	w.WriteHeader(resp.StatusCode)
	var dst io.Writer = w
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
		dst = &flushingWriter{Writer: w}
	}
	if _, err := io.Copy(dst, resp.Body); err != nil {
		panic(http.ErrAbortHandler)
	}
}
