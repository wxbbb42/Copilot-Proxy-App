package bridge

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	configfile "github.com/wxbbb42/Copilot-Proxy-App/internal/config"
	agymodel "github.com/wxbbb42/Copilot-Proxy-App/internal/providers/antigravity"
)

func TestGoogleProfileLaunchIsolation(t *testing.T) {
	for _, platform := range []string{"darwin", "windows"} {
		t.Run(platform, func(t *testing.T) {
			base := testApp(t, nil)
			opts := base.options
			opts.Desktop = true
			opts.Ports.Antigravity = 31925
			a, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer a.Stop()
			if !a.googleProfile {
				t.Fatal("desktop must use Google sign-in by default")
			}
			a.state = session{Token: "synthetic", Antigravity: true}
			a.rawModels = []object{antigravityTestModel()}
			a.rawAt = time.Now()
			personal := a.antigravityUserConfigPath()
			legacy := filepath.Join(a.path("antigravity-profile"), "home", ".gemini", "config", "config.json")
			for _, p := range []string{personal, legacy} {
				if err := configfile.WriteAtomic(p, []byte(`{"userSettings":{"keep":true}}`)); err != nil {
					t.Fatal(err)
				}
			}
			if err := configfile.WriteJSON(a.antigravityConfigPath(), object{"other": true, "customModelsConfig": object{"customModels": []any{object{"modelName": "own"}}}}); err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 2; i++ {
				if err := a.injectAntigravity(context.Background()); err != nil {
					t.Fatal(err)
				}
			}
			for _, p := range []string{personal, legacy} {
				if data, err := os.ReadFile(p); err != nil || string(data) != `{"userSettings":{"keep":true}}` {
					t.Fatal("changed previous profile")
				}
			}
			doc, _, err := antigravityReadConfig(a.antigravityConfigPath())
			rows := arr(nested(doc, "customModelsConfig", "customModels"))
			if err != nil || doc["gateway"] != nil || doc["other"] != true || len(rows) != 5 || obj(rows[0])["modelName"] != "own" {
				t.Fatal("incorrect profile")
			}
			t.Setenv("GEMINI_API_KEY", "external")
			t.Setenv("AICODE_ENDPOINT_URL", "external")
			t.Setenv("CLOUD_CODE_URL", "external")
			l := desktopLauncher{Platform: platform, AntigravityData: a.antigravityElectronData(), AntigravityHome: a.antigravityProfileHome(), AntigravityEnv: a.googleLaunchOverrides}
			env, err := l.antigravityEnvironment()
			if err != nil {
				t.Fatal(err)
			}
			key, err := a.localGatewayKey("antigravity-gateway.key", true)
			if err != nil || !contains(env, "GEMINI_API_KEY="+key) || !contains(env, "CLOUD_CODE_URL=http://127.0.0.1:31925") || !contains(env, "GOOGLE_GEMINI_BASE_URL=http://127.0.0.1:31925") || contains(env, "GEMINI_API_KEY=external") || os.Getenv("GEMINI_API_KEY") != "external" {
				t.Fatal("invalid child environment")
			}
			for _, v := range env {
				if strings.HasPrefix(v, "AICODE_ENDPOINT_URL=") {
					t.Fatal("Remote Control must keep the native endpoint")
				}
			}
			if err := configfile.WriteJSON(a.path("antigravity-wire.json"), object{"wireProtocol": "genai"}); err != nil {
				t.Fatal(err)
			}
			fallback, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer fallback.Stop()
			if fallback.googleProfile || fallback.antigravityConfigPath() != legacy {
				t.Fatal("legacy profile inaccessible")
			}
		})
	}
}

func TestCloudCodeCatalogAndGenerationBoundaries(t *testing.T) {
	var google, copilot int
	a := antigravityTestApp(t, func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Cookie") != "" || r.Header.Get("X-Goog-Api-Key") != "" {
			t.Fatal("unexpected credential forwarding")
		}
		switch r.URL.Host {
		case "daily-cloudcode-pa.googleapis.com":
			google++
			if r.Header.Get("Authorization") != "Bearer google-fixture" || r.URL.Scheme != "https" {
				t.Fatal("unexpected Cloud Code request")
			}
			if r.URL.Path == "/v1internal:generateContent" {
				return response(429, object{"error": "quota"}), nil
			}
			if r.URL.Path == "/v1internal:redirect" {
				res := response(302, nil)
				res.Header.Set("Location", "https://example.invalid")
				return res, nil
			}
			res := response(200, object{"models": object{"original": object{"model": "MODEL_PLACEHOLDER_M334"}}, "defaultModel": "original", "agentModelSorts": []any{object{"displayName": "Recommended", "groups": []any{object{"modelIds": []any{"original"}}}}}})
			var encoded bytes.Buffer
			zipped := gzip.NewWriter(&encoded)
			if _, err := io.Copy(zipped, res.Body); err != nil {
				t.Fatal(err)
			}
			if err := zipped.Close(); err != nil {
				t.Fatal(err)
			}
			res.Header.Set("Content-Encoding", "gzip")
			res.Body = io.NopCloser(&encoded)
			return res, nil
		case "api.githubcopilot.com":
			copilot++
			if r.Header.Get("Authorization") != "Bearer synthetic-copilot" || r.URL.Path != "/chat/completions" {
				t.Fatal("wrong inference authority")
			}
			b, err := readObject(r.Body, 1<<20)
			if err != nil || b["reasoning_effort"] != "high" || b["model"] != "gemini-4-neon" {
				t.Fatal("incorrect model or effort")
			}
			return response(200, object{"choices": []any{object{"message": object{"content": "fixture reply"}, "finish_reason": "stop"}}}), nil
		}
		return nil, fmt.Errorf("unexpected host")
	})
	a.googleProfile = true
	key, err := a.localGatewayKey("antigravity-gateway.key", true)
	if err != nil {
		t.Fatal(err)
	}
	post := func(path, auth, origin string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", path, strings.NewReader(`{"contents":[{"role":"user","parts":[{"text":"test"}]}]}`))
		r.Header.Set("Cookie", "synthetic-cookie")
		r.Header.Set("Authorization", "Bearer "+auth)
		r.Header.Set("Origin", origin)
		r.Header.Set("X-Goog-Api-Key", key)
		w := httptest.NewRecorder()
		a.serveAntigravity(w, r)
		return w
	}
	catalog := "/v1internal:fetchAvailableModels"
	for _, tc := range []struct {
		path, auth, origin string
		want               int
	}{
		{catalog, key, "", 401}, {catalog, "google-fixture", "https://example.invalid", 403}, {"/v1internal:redirect", "google-fixture", "", 502}, {"/v1internal:generateContent", "google-fixture", "", 429},
	} {
		if got := post(tc.path, tc.auth, tc.origin); got.Code != tc.want {
			t.Fatal(tc.path, got.Code)
		}
	}
	w := post(catalog, "google-fixture", "")
	doc, err := readObject(w.Body, 1<<20)
	if err != nil || w.Code != 200 || doc["defaultModel"] != "original" || len(obj(doc["models"])) != 5 || len(arr(obj(arr(doc["agentModelSorts"])[0])["groups"])) != 2 {
		t.Fatal("picker merge", w.Code, err)
	}
	row := obj(obj(doc["models"])["bifrost/gemini-4-neon-high"])
	if row["modelUrl"] != "gemini-api://gemini-4-neon@high" || row["model"] == "MODEL_PLACEHOLDER_M334" || row["supportsImages"] != true {
		t.Fatal("invalid model contract")
	}
	if agymodel.AddCloudModels(doc, agymodel.Models(a.rawModels)) != 0 {
		t.Fatal("repeated merge changed catalog")
	}
	w = post("/v1beta/models/gemini-4-neon@high:generateContent", "google-fixture", "")
	if w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte("fixture reply")) || google != 3 || copilot != 1 {
		t.Fatal(w.Code, google, copilot)
	}
	a.state.Antigravity = false
	if post(catalog, "google-fixture", "").Code != 401 || google != 3 {
		t.Fatal("disabled route still active")
	}
}
