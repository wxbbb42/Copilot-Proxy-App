package bridge

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/png"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func screenFixture(t *testing.T, width, height int, alpha byte) string {
	t.Helper()
	im := image.NewNRGBA(image.Rect(0, 0, width, height))
	rng := rand.New(rand.NewPCG(3, 4))
	for i := 0; i < len(im.Pix); i += 4 {
		n := rng.Uint32()
		im.Pix[i], im.Pix[i+1], im.Pix[i+2], im.Pix[i+3] = byte(n), byte(n>>8), byte(n>>16), alpha
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, im); err != nil {
		t.Fatal(err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}
func historyFixture(urls ...string) object {
	inputs := []any{}
	for _, url := range urls {
		inputs = append(inputs, object{"role": "user", "content": []any{object{"type": "input_image", "image_url": url, "detail": "high"}}})
	}
	return object{"input": inputs}
}

func TestImageHistoryCompressesBeforeOmitting(t *testing.T) {
	src := screenFixture(t, 420, 320, 255)
	body := historyFixture(src, src, src)
	n := len(jsonBytes(body))
	wire, stats, err := prepareImages(context.Background(), body, n, codexImageLimits{n * 85 / 100, 64})
	if err != nil || len(wire) > n*85/100 || stats.ImagesOmitted != 0 || stats.ImagesCompressed != 1 {
		t.Fatal(stats, err)
	}
	old := codexTestMessageImage(body, 0, 0)
	_, kind, cfg := imageBytes(str(old["image_url"]))
	if kind != "jpeg" || cfg.Width != 420 || old["detail"] != "high" || codexTestMessageImage(body, 2, 0)["image_url"] != src {
		t.Fatal("resolution, detail or latest image changed")
	}
}

func TestImageHistoryTransparentResizeAndBounds(t *testing.T) {
	src := screenFixture(t, 1280, 128, 120)
	w := imageWork{ctx: context.Background(), deadline: time.Now().Add(time.Minute), pixels: 1 << 20}
	if w.encode(src, 0) != "" {
		t.Fatal("lost alpha")
	}
	b, kind, cfg := imageBytes(w.encode(src, 2))
	if kind != "png" || cfg.Width != 960 || cfg.Height != 96 {
		t.Fatal(kind, cfg)
	}
	im, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, a := im.At(1, 1).RGBA(); a != 120*257 {
		t.Fatal(a)
	}
	w.pixels = 1
	if w.encode(src, 2) != "" {
		t.Fatal("pixel budget ignored")
	}
}
func TestImageHistoryOnlySendsOmissionNotice(t *testing.T) {
	src := screenFixture(t, 48, 48, 255)
	latest := screenFixture(t, 16, 16, 255)
	a := testApp(t, func(r *http.Request) (*http.Response, error) {
		b, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(b, []byte(src)) || !bytes.Contains(b, []byte(latest)) || !bytes.Contains(b, []byte(codexImageOmissionText)) || bytes.Contains(b, []byte("image-context")) {
			t.Fatal("incorrect outgoing image replacement")
		}
		return response(200, object{}), nil
	})
	a.state = session{Token: "synthetic", Codex: true}
	a.bearer = "synthetic"
	a.expiry = float64(time.Now().Add(time.Hour).Unix())
	a.models.sessionStarted = true
	if err := os.MkdirAll(a.path(""), 0700); err != nil {
		t.Fatal(err)
	}
	urls := []string{src}
	for len(urls) < 65 {
		urls = append(urls, latest)
	}
	original := jsonBytes(historyFixture(urls...))
	rec := httptest.NewRecorder()
	a.codex(rec, httptest.NewRequest("POST", "/v1/responses", bytes.NewReader(original)))
	if rec.Code != 200 || !strings.Contains(a.imageSummary, "64/65 images") {
		t.Fatal(rec.Code, a.imageSummary)
	}
	if err := filepath.WalkDir(a.options.Home, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() || entry.Name() == "image-context" {
			t.Fatal("unexpected disk write", path)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(original, jsonBytes(historyFixture(urls...))) {
		t.Fatal("original input changed")
	}
}
func TestImageHistoryProtectsLastUserImageAndRejectsImpossibleRequest(t *testing.T) {
	src := screenFixture(t, 64, 64, 255)
	body := historyFixture(src)
	body["input"] = append(arr(body["input"]), object{"type": "function_call_output", "call_id": "test", "output": []any{codexTestImage("old")}})
	_, _, err := prepareImages(context.Background(), body, len(jsonBytes(body)), codexImageLimits{128, 1})
	if !errors.Is(err, errCodexResponsesRequestTooLarge) || codexTestMessageImage(body, 0, 0)["image_url"] != src {
		t.Fatal("latest user image silently lost", err)
	}
}
func TestImageHistoryUpstream413DoesNotReplay(t *testing.T) {
	calls := 0
	a := testApp(t, func(r *http.Request) (*http.Response, error) {
		calls++
		return response(413, object{"detail": "private upstream response"}), nil
	})
	a.state = session{Token: "synthetic", Codex: true}
	a.bearer = "synthetic"
	a.expiry = float64(time.Now().Add(time.Hour).Unix())
	a.models.sessionStarted = true
	rec := httptest.NewRecorder()
	a.codex(rec, httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"test","input":"hello"}`)))
	if calls != 1 || rec.Code != 413 || !strings.Contains(rec.Body.String(), "request_too_large") || strings.Contains(rec.Body.String(), "private") {
		t.Fatal(calls, rec.Code)
	}
}

func TestImageStatsResetWithAccount(t *testing.T) {
	a := testApp(t, nil)
	epoch := a.imageCtx
	a.recordImageStats(epoch, codexImageCompaction{InputBytes: 32 << 20, OutputBytes: 25 << 20, ImagesKept: 3, ImagesBefore: 4})
	if !strings.Contains(a.imageSummary, "3/4 images") {
		t.Fatal("missing summary")
	}
	a.mu.Lock()
	a.resetImagesLocked()
	a.mu.Unlock()
	a.recordImageStats(epoch, codexImageCompaction{})
	if a.imageSummary != "" {
		t.Fatal("retired session stats reused")
	}
}

func TestImageHistoryOrientation(t *testing.T) {
	if !normalOrientation([]byte("MM\x00\x2a\x00\x00\x00\x08\x00\x00")) {
		t.Fatal("ordinary Apple screenshot metadata rejected")
	}
	for _, data := range [][]byte{nil, []byte("II\x2a\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00\x06\x00\x00\x00"), []byte("II\x2a\x00\xff\xff\xff\xff")} {
		if normalOrientation(data) {
			t.Fatal("unsafe to re-encode")
		}
	}
}
