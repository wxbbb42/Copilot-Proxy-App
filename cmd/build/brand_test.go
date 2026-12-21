package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wxbbb42/Copilot-Proxy-App/internal/brand"
)

func TestCurrentReleaseNames(t *testing.T) {
	if brand.Name != "Bifröst" || brand.MacApp != "Bifröst.app" || brand.MacArchive != "Bifrost-macOS.zip" || brand.WindowsEXE != "Bifrost.exe" || brand.CoreARM64 != "bifrost-arm64" {
		t.Fatal("native artifact names changed")
	}
	root := filepath.Join("..", "..")
	for _, file := range []string{"macos/Sources/AppDelegate.swift", "macos/manifest.json", "assets/native-messages.json", "assets/third-party-notices.txt", ".github/workflows/native.yml", "package.json"} {
		b, err := os.ReadFile(filepath.Join(root, file))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(strings.ToLower(string(b)), "kobashi") {
			t.Errorf("unexpected old product label in %s", file)
		}
		if strings.HasSuffix(file, ".yml") {
			for _, name := range releaseFiles {
				if !bytes.Contains(b, []byte("installer: "+name)) {
					t.Error("missing release artifact", name)
				}
			}
		}
	}
}
func TestWindowsBrandResources(t *testing.T) {
	const version = "3.3.0-dev.1"
	data := append(versionResource(version), []byte(`name="`+brand.BundleID+`" version="`+numericVersion(version)+`"`)...)
	if err := verifyWindowsIdentity(data, version); err != nil {
		t.Fatal(err)
	}
	if err := verifyWindowsIdentity(data, "1.0.0"); err == nil {
		t.Fatal("stale Windows version accepted")
	}
}
