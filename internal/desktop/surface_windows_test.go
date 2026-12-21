//go:build windows

package desktop

import (
	"bytes"
	"testing"
)

func TestCompactDeviceSpinnerUsesItsVisibleCenter(t *testing.T) {
	const offset = 17.0
	if got := deviceSpinnerTheta(45, 362+offset, offset, 0); got != 0 {
		t.Fatalf("right-hand spinner point has angle %v, want 0", got)
	}
	if got := deviceSpinnerTheta(39, 368+offset, offset, 0); got < 1.5707 || got > 1.5709 {
		t.Fatalf("bottom spinner point has angle %v, want pi/2", got)
	}
}

func TestWindowsCanvasAndPrimarySurfacesAreSolid(t *testing.T) {
	wantRGB := map[bool]map[string]uint32{
		true:  {"base": 0x101114, "panel": 0x191b20, "tile": 0x1c1e23, "button": 0x24262b, "button-hover": 0x393b42, "code": 0x181a1e},
		false: {"base": 0xf9fafb, "panel": 0xffffff, "tile": 0xeff1f4, "button": 0xfeffff, "button-hover": 0xeaedf0, "code": 0xebeef1},
	}
	for _, dark := range []bool{false, true} {
		w := &Window{dpi: 96, view: "idle", dark: dark, noTransitions: true, palette: themePalette(dark, false), status: map[string]any{}, settings: map[string]any{}}
		w.rebuildSurface()
		want := visualNRGBA(w.visualTheme().Base, 1)
		for _, point := range [][2]int{{5, 5}, {200, 55}, {394, 150}, {5, 443}, {394, 443}} {
			if got := w.surface.NRGBAAt(point[0], point[1]); got != want || got.A != 255 {
				t.Fatalf("dark=%t canvas at %v is not a solid opaque colour: got=%v want=%v", dark, point, got, want)
			}
		}
		theme := w.visualTheme()
		for name, fill := range map[string]visualColor{"base": {theme.Base, 1}, "card": theme.Card, "panel": theme.Panel, "button": theme.Button, "button-hover": theme.ButtonHover, "code": theme.Code, "tile": theme.Tile} {
			expectedName := name
			if name == "card" {
				expectedName = "base"
			}
			if fill.A != 1 || fill.RGB != wantRGB[dark][expectedName] {
				t.Fatalf("dark=%t %s lost the Bifröst opaque optical colour: got=%06x/%.2f want=%06x/1", dark, name, fill.RGB, fill.A, wantRGB[dark][expectedName])
			}
		}
	}
}

func TestHighContrastSceneRetainsSystemColors(t *testing.T) {
	w := &Window{dpi: 96, view: "connected", highContrast: true, noTransitions: true, palette: themePalette(false, true), status: map[string]any{"claudeEnabled": true, "codexEnabled": true, "grokEnabled": true, "workbuddyEnabled": true}, settings: map[string]any{}}
	w.rebuildSurface()
	for _, point := range [][2]int{{200, 50}, {200, 100}, {200, 150}, {200, 200}, {200, 250}, {200, 350}, {200, 443}} {
		if got := visualRGB(w.surface.NRGBAAt(point[0], point[1])); got != w.palette.background {
			t.Errorf("high contrast scene used CSS colors at %v: %06x instead of %06x", point, got, w.palette.background)
		}
	}
	if got := visualRGB(w.surface.NRGBAAt(32, 200)); got != w.palette.text {
		t.Errorf("system foreground border lost: %06x != %06x", got, w.palette.text)
	}
}

func TestPrismMotionAndAccessibility(t *testing.T) {
	w := &Window{dpi: 96, dark: true, view: "idle", animation: true, status: map[string]any{}}
	if err := w.loadArtwork(); err != nil {
		t.Fatal(err)
	}
	frame := func(phase float64) []byte {
		w.phase = phase
		w.surface = nil
		w.rebuildSurface()
		return w.surface.Pix
	}
	if bytes.Equal(frame(0), frame(1)) {
		t.Fatal("no motion along the bridge")
	}
	w.reducedMotion = true
	if !bytes.Equal(frame(0), frame(1)) {
		t.Fatal("reduced motion must freeze all trails")
	}
	w.reducedMotion = false
	w.view = "connected"
	w.staticSurface = nil
	if !bytes.Equal(frame(0), frame(1)) {
		t.Fatal("all paused bridges must stop moving")
	}
	w.status["claudeEnabled"] = true
	if !bytes.Equal(frame(0), frame(1)) {
		t.Fatal("idle clients should stay still")
	}
	w.status["activity"] = map[string]any{"count": float64(1), "labels": map[string]any{"claude": "Streaming · 2s"}}
	if bytes.Equal(frame(0), frame(1)) {
		t.Fatal("an active bridge should light the header")
	}
}
