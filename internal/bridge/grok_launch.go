package bridge

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/wxbbb42/Copilot-Proxy-App/internal/brand"

	"path/filepath"
	"regexp"
	"strings"
	"time"
)

func (l *desktopLauncher) grokInstance(ctx context.Context, app string) (*grokInstance, error) {
	asn, err := l.run(ctx, "/usr/bin/lsappinfo", "-nonames", "find", "-bundleid", "com.grokapp.desktop")
	if err != nil {
		return nil, err
	}
	asn = strings.TrimSpace(asn)
	if asn == "" {
		return nil, nil
	}
	if !regexp.MustCompile(`(?i)^ASN:0x[\da-f]+-0x[\da-f]+:$`).MatchString(asn) {
		return nil, errors.New("grok_other_profile_running")
	}
	info, err := l.run(ctx, "/usr/bin/lsappinfo", "info", "-only", "pid", "-only", "bundlepath", asn)
	if err != nil {
		return nil, err
	}
	pid := regexp.MustCompile(`(?m)^"pid"=(\d+)$`).FindStringSubmatch(info)
	path := regexp.MustCompile(`(?m)^"LSBundlePath"=(.*)$`).FindStringSubmatch(info)
	var bundle string
	if len(path) < 2 || json.Unmarshal([]byte(path[1]), &bundle) != nil || len(pid) < 2 || !sameDesktopPath(bundle, app) {
		return nil, errors.New("grok_other_profile_running")
	}
	return &grokInstance{ASN: asn, PID: pid[1]}, nil
}
func (l *desktopLauncher) grokOwnsLog(ctx context.Context, instance *grokInstance, root string) bool {
	logs := filepath.Join(root, "logs")
	if !l.Exists(logs) {
		return false
	}
	output, err := l.run(ctx, "/usr/sbin/lsof", "-nP", "-a", "-p", instance.PID, "-F", "pfan", "+d", logs)
	if err != nil && output == "" {
		return false
	}
	matching, writable := false, false
	for _, field := range strings.Split(output, "\n") {
		if len(field) == 0 {
			continue
		}
		switch field[0] {
		case 'p':
			matching = field == "p"+instance.PID
		case 'f':
			writable = false
		case 'a':
			writable = field == "aw" || field == "au"
		case 'n':
			name := field[1:]
			if matching && writable && regexp.MustCompile(`^app\.log\.\d{4}-\d{2}-\d{2}$`).MatchString(filepath.Base(name)) && sameDesktopPath(filepath.Dir(name), logs) {
				return true
			}
		}
	}
	return false
}

const activateGrokScript = `ObjC.import("AppKit");
function run(args) {
  const app = $.NSRunningApplication.runningApplicationWithProcessIdentifier(Number(args[0]));
  if (ObjC.unwrap(app.bundleIdentifier) !== args[1] || app.terminated) return "missing";
  return app.activateWithOptions(3) ? "activated" : "refused";
}`

func (l *desktopLauncher) openGrok(ctx context.Context) (object, error) {
	if l.Platform == "windows" {
		return l.openWindowsGrokBuild(ctx)
	}
	if l.Platform != "darwin" {
		return nil, errors.New("unsupported_platform")
	}
	ready := func() bool { return ctx.Err() == nil && l.Ready != nil && l.Ready() }
	if !ready() {
		return nil, errors.New("bridge_not_ready")
	}
	root := filepath.Join(l.Home, brand.StateDirectory, "grok-desktop")
	app := ""
	for _, candidate := range []string{"/Applications/Grok.app", filepath.Join(l.Home, "Applications", "Grok.app")} {
		if !l.Exists(filepath.Join(candidate, "Contents", "Info.plist")) || !l.Exists(filepath.Join(candidate, "Contents", "MacOS", "grok-app")) {
			continue
		}
		info, e := l.readPlist(ctx, candidate)
		if e == nil && info["CFBundleIdentifier"] == "com.grokapp.desktop" && info["CFBundleExecutable"] == "grok-app" {
			app = candidate
			break
		}
	}
	if app == "" {
		return nil, errors.New("desktop_not_found")
	}
	focus := func(instance *grokInstance, state string) (object, error) {
		if !ready() {
			return nil, errors.New("bridge_not_ready")
		}
		result, e := l.run(ctx, "/usr/bin/osascript", "-l", "JavaScript", "-e", activateGrokScript, instance.PID, "com.grokapp.desktop")
		if e != nil || strings.TrimSpace(result) != "activated" {
			return nil, errors.New("launch_failed")
		}
		if !ready() {
			return nil, errors.New("bridge_not_ready")
		}
		return object{"state": state}, nil
	}
	before, err := l.grokInstance(ctx, app)
	if err != nil {
		return nil, err
	}
	if before != nil {
		if l.confirmed == nil || *l.confirmed != *before || !l.grokOwnsLog(ctx, before, root) {
			return nil, errors.New("grok_other_profile_running")
		}
		// An open window can outlive a catalog change. Refresh only after
		// confirming that this instance owns the managed profile.
		if _, _, err := l.Prepare(ctx); err != nil {
			return nil, err
		}
		return focus(before, "already_running")
	}
	l.confirmed = nil
	if !ready() {
		return nil, errors.New("bridge_not_ready")
	}
	prepared, agentHome, err := l.Prepare(ctx)
	if err != nil {
		return nil, err
	}
	if prepared != root || agentHome != filepath.Join(root, "agent-home") {
		return nil, errors.New("profile_conflict")
	}
	if !ready() {
		return nil, errors.New("bridge_not_ready")
	}
	if instance, e := l.grokInstance(ctx, app); e != nil {
		return nil, e
	} else if instance != nil {
		return nil, errors.New("grok_other_profile_running")
	}
	if _, err = l.run(ctx, "/usr/bin/open", "-g", "--env", "GROK_APP_HOME="+root, "--env", "GROK_HOME="+agentHome, app); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(8 * time.Second)
	for {
		if !ready() {
			return nil, errors.New("bridge_not_ready")
		}
		instance, e := l.grokInstance(ctx, app)
		if e != nil {
			return nil, e
		}
		if instance != nil && l.grokOwnsLog(ctx, instance, root) {
			l.confirmed = instance
			return focus(instance, "opened")
		}
		if time.Now().After(deadline) {
			if instance != nil {
				return nil, errors.New("grok_other_profile_running")
			}
			return nil, errors.New("launch_pending")
		}
		if e = l.Wait(ctx); e != nil {
			return nil, e
		}
	}
}
