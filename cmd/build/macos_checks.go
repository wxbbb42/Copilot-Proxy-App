package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
)

func checkMac(smoke bool) error {
	if !smoke {
		if err := checkMacHarness("toggles.swift"); err != nil {
			return err
		}
		if err := checkMacHarness("state.swift"); err != nil {
			return err
		}
		if err := checkMacHarness("startup.swift"); err != nil {
			return err
		}
	}
	test := "lifecycle.swift"
	if smoke {
		test = "smoke.swift"
	}
	return checkMacHarness(test)
}

func checkMacHarness(test string) error {
	if runtime.GOOS != "darwin" {
		return errors.New("Cocoa lifecycle checks require a macOS graphical login session")
	}
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	temp, err := localPath(os.TempDir(), root)
	if err != nil {
		return err
	}
	workspace, err := os.MkdirTemp(temp, "bifrost-cocoa-check-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(workspace)
	manifest, err := readMacManifest(root)
	if err != nil {
		return err
	}
	entry := filepath.Join(workspace, "main.swift")
	if err = copyFile(filepath.Join(root, "macos", "tests", test), entry); err != nil {
		return err
	}
	app := filepath.Join(workspace, "Bifröst Lifecycle Test.app", "Contents")
	if err = os.MkdirAll(filepath.Join(app, "MacOS"), 0700); err != nil {
		return err
	}
	for _, name := range manifest.Resources {
		if err = copyFile(filepath.Join(root, "assets", name), filepath.Join(app, "Resources", name)); err != nil {
			return err
		}
	}
	plist := `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>CFBundleExecutable</key><string>lifecycle-check</string><key>CFBundleName</key><string>Bifröst Lifecycle Test</string><key>CFBundleIdentifier</key><string>com.wxbbb42.bifrost.lifecycle-test</string><key>CFBundlePackageType</key><string>APPL</string></dict></plist>`
	if err = os.WriteFile(filepath.Join(app, "Info.plist"), []byte(plist), 0600); err != nil {
		return err
	}
	executable := filepath.Join(app, "MacOS", "lifecycle-check")
	if err = manifest.compile(workspace, os.Environ(), root, entry, executable, ""); err != nil {
		return err
	}
	return run(workspace, os.Environ(), executable)
}

type macManifest struct{ Sources, Resources []string }

func readMacManifest(root string) (macManifest, error) {
	var m macManifest
	b, err := os.ReadFile(filepath.Join(root, "macos", "manifest.json"))
	if err != nil {
		return m, err
	}
	err = json.Unmarshal(b, &m)
	return m, err
}
func (m macManifest) compile(workspace string, env []string, root, entry, output, target string) error {
	args := []string{"--toolchain", "XcodeDefault", "swiftc", "-O", "-whole-module-optimization", "-module-cache-path", filepath.Join(workspace, "swift-module-cache"), "-framework", "Cocoa"}
	if target != "" {
		args = append(args, "-target", target)
	}
	for _, source := range m.Sources {
		args = append(args, filepath.Join(root, source))
	}
	return run(workspace, env, "xcrun", append(args, entry, "-o", output)...)
}
