package bridge

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestUpdateVersionComparison(t *testing.T) {
	for _, tc := range []struct {
		local, remote string
		want          bool
	}{
		{"3.9.9", "v3.10.0", true}, {"3.5.0-dev.1", "v3.5.0", true}, {"3.5.0", "v3.5.0", false}, {"4.1.0", "v4.0.9", false},
	} {
		if got, err := newerRelease(tc.local, tc.remote); err != nil || got != tc.want {
			t.Fatal(tc, got, err)
		}
	}
	if _, err := newerRelease("3.5.0", "v3.6.0-beta"); err == nil {
		t.Fatal("unstable tag")
	}
}
func TestPublicUpdateCheck(t *testing.T) {
	calls := 0
	a := testApp(t, func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "HEAD" || r.URL.String() != releasesPage+"latest" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Fatal("unexpected release request")
		}
		res := response(302, nil)
		res.Header.Set("Location", releasesPage+"tag/v4.0.0")
		res.Request = r
		return res, nil
	})
	a.options.Version = "3.5.0"
	a.state.Token = "synthetic"
	out := controlCall(a, "/api/updates/check", object{})
	if calls != 1 || out.Code != 200 || !strings.Contains(out.Body.String(), `"available":true`) || strings.Contains(out.Body.String(), "example.invalid") {
		t.Fatal(out.Body.String())
	}
}

func TestCheckCurrentPublicRelease(t *testing.T) {
	if os.Getenv("BIFROST_CHECK_PUBLIC_RELEASE") != "1" {
		t.Skip("opt in to public release check")
	}
	a := testApp(t, nil)
	a.client = newHTTPClient()
	a.options.Version = "3.4.0"
	out, err := a.checkUpdates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Log(out["message"])
}
func TestUpdateCheckRejectsForeignLocationsAndFailures(t *testing.T) {
	for _, code := range []int{302, 403, 429, 200} {
		calls := 0
		a := testApp(t, func(r *http.Request) (*http.Response, error) {
			calls++
			res := response(code, object{"tag_name": "v4.0.0", "draft": true})
			res.Header.Set("Location", "https://example.invalid")
			return res, nil
		})
		a.options.Version = "3.4.0"
		if result, err := a.checkUpdates(context.Background()); err == nil || result != nil || calls != 1 {
			t.Fatal(code, calls, result)
		}
	}
}
