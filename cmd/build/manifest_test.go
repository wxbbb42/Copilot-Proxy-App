package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/wxbbb42/Copilot-Proxy-App/internal/providers"
)

func TestSharedCocoaInputs(t *testing.T) {
	root := filepath.Join("..", "..")
	m, err := readMacManifest(root)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	check := func(path string) {
		if !filepath.IsLocal(path) || seen[path] {
			t.Fatal("invalid or duplicate manifest entry", path)
		}
		seen[path] = true
		if info, err := os.Stat(filepath.Join(root, path)); err != nil || !info.Mode().IsRegular() {
			t.Fatal("missing build input", path)
		}
	}
	for _, path := range m.Sources {
		if filepath.Dir(filepath.FromSlash(path)) != filepath.Join("macos", "Sources") {
			t.Fatal("unexpected entry point", path)
		}
		check(path)
	}
	files, err := filepath.Glob(filepath.Join(root, "macos", "Sources", "*.swift"))
	if err != nil || len(files) != len(m.Sources) {
		t.Fatal("unlisted Swift source", files, err)
	}
	for _, asset := range m.Resources {
		check(filepath.Join("assets", asset))
	}
	required := []string{"native-messages.json", "providers.json", "github.png", "theme-sun.png", "refresh-models.png", "theme-moon.png", "bifrost.png", "bifrost-template.png", "portal-dark.png", "portal-light.png", "bifrost-mask.png"}
	for _, p := range providers.All() {
		required = append(required, p.ID+".png", p.Menu+".png")
	}
	for _, name := range required {
		if !seen[filepath.Join("assets", name)] {
			t.Error("missing Cocoa resource", name)
		}
	}
}
