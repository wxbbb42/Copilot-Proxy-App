package bridge

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func (a *App) explicitWorkBuddyDataDir() string {
	if a.options.WorkBuddyHome != "" {
		return a.options.WorkBuddyHome
	}
	for _, name := range []string{"WORKBUDDY_CONFIG_DIR", "CODEBUDDY_CONFIG_DIR"} {
		if configured := strings.TrimSpace(os.Getenv(name)); configured != "" {
			return configured
		}
	}
	return ""
}

func workbuddyTargetName(path string) string {
	switch strings.ToLower(filepath.Base(filepath.Dir(path))) {
	case ".workbuddy-ai":
		return workbuddyInternational
	case ".workbuddy":
		return workbuddyDomestic
	default:
		return workbuddyCustom
	}
}

func workbuddyPathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func workbuddyPathKey(path string) string {
	if absolute, err := filepath.Abs(path); err == nil {
		path = absolute
	}
	path = filepath.Clean(path)
	if runtime.GOOS == "windows" {
		path = strings.ToLower(path)
	}
	return path
}

func workbuddySamePath(left, right string) bool {
	return workbuddyPathKey(left) == workbuddyPathKey(right)
}

func workbuddySupportedInstall(root, launcher, runtimeName string) bool {
	record, err := os.ReadFile(filepath.Join(root, "activation.record"))
	fields := strings.Fields(string(record))
	return err == nil && len(fields) >= 4 && fields[0] == "WB-ACTIVATION-1" && fields[2] == "healthy" && fields[3] == "5.12.3" &&
		workbuddyPathExists(filepath.Join(root, launcher)) && workbuddyPathExists(filepath.Join(root, "versions", fields[3], runtimeName))
}

func workbuddyMacBundleSupported(plist, bundle string) bool {
	if runtime.GOOS != "darwin" || !workbuddyPathExists(plist) {
		return false
	}
	value := func(key string) string {
		output, err := exec.Command("/usr/bin/plutil", "-extract", key, "raw", "-o", "-", plist).Output()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(output))
	}
	return value("CFBundleIdentifier") == bundle && value("CFBundleShortVersionString") == "5.12.3"
}

func (a *App) workbuddyHostInstallations() map[string]bool {
	installed := map[string]bool{}
	realHome, err := os.UserHomeDir()
	if err != nil || !workbuddySamePath(realHome, a.options.Home) {
		return installed
	}
	if runtime.GOOS == "windows" {
		local := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
		roots := map[string][]string{}
		if local != "" {
			roots[workbuddyInternational] = append(roots[workbuddyInternational], filepath.Join(local, "Programs", "WorkBuddyAI"), filepath.Join(local, "Programs", "WorkBuddy AI"), filepath.Join(local, "WorkBuddy AI"))
			roots[workbuddyDomestic] = append(roots[workbuddyDomestic], filepath.Join(local, "Programs", "WorkBuddy"), filepath.Join(local, "WorkBuddy"))
		}
		for _, key := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
			if base := strings.TrimSpace(os.Getenv(key)); base != "" {
				roots[workbuddyInternational] = append(roots[workbuddyInternational], filepath.Join(base, "WorkBuddy AI"))
				roots[workbuddyDomestic] = append(roots[workbuddyDomestic], filepath.Join(base, "WorkBuddy"))
			}
		}
		for _, root := range roots[workbuddyInternational] {
			installed[workbuddyInternational] = installed[workbuddyInternational] || workbuddySupportedInstall(root, "WorkBuddyAI.exe", "WorkBuddyAI-app.exe")
		}
		for _, root := range roots[workbuddyDomestic] {
			installed[workbuddyDomestic] = installed[workbuddyDomestic] || workbuddySupportedInstall(root, "WorkBuddy.exe", "WorkBuddy-app.exe")
		}
	} else if runtime.GOOS == "darwin" {
		for _, plist := range []string{"/Applications/WorkBuddy AI.app/Contents/Info.plist", filepath.Join(a.options.Home, "Applications", "WorkBuddy AI.app", "Contents", "Info.plist")} {
			installed[workbuddyInternational] = installed[workbuddyInternational] || workbuddyMacBundleSupported(plist, "com.workbuddy.workbuddy-ai")
		}
		for _, plist := range []string{"/Applications/WorkBuddy.app/Contents/Info.plist", filepath.Join(a.options.Home, "Applications", "WorkBuddy.app", "Contents", "Info.plist")} {
			installed[workbuddyDomestic] = installed[workbuddyDomestic] || workbuddyMacBundleSupported(plist, "com.tencent.workbuddy.mac")
		}
	}
	return installed
}

func (a *App) discoveredWorkBuddyTargets() []workbuddyConfigTarget {
	if configured := a.explicitWorkBuddyDataDir(); configured != "" {
		return []workbuddyConfigTarget{{Name: workbuddyTargetName(filepath.Join(configured, "models.json")), Path: filepath.Join(configured, "models.json")}}
	}
	installed := a.workbuddyHostInstallations()
	realHome, homeErr := os.UserHomeDir()
	isolated := homeErr != nil || !workbuddySamePath(realHome, a.options.Home)
	candidates := []workbuddyConfigTarget{
		{Name: workbuddyInternational, Path: filepath.Join(a.options.Home, ".workbuddy-ai", "models.json")},
		{Name: workbuddyDomestic, Path: filepath.Join(a.options.Home, ".workbuddy", "models.json")},
	}
	targets := []workbuddyConfigTarget{}
	for _, target := range candidates {
		if installed[target.Name] || (isolated && workbuddyPathExists(filepath.Dir(target.Path))) {
			targets = append(targets, target)
		}
	}
	if len(targets) == 0 && isolated {
		// Isolated homes have no host installation to inspect. Preserve the
		// established single-target default for synthetic tests and development.
		targets = append(targets, candidates[0])
	}
	return targets
}

func (a *App) workbuddyConfigTargets(journal *workbuddyConfigJournal) []workbuddyConfigTarget {
	targets := a.discoveredWorkBuddyTargets()
	seen := map[string]bool{}
	for _, target := range targets {
		seen[workbuddyPathKey(target.Path)] = true
	}
	if journal != nil {
		if journal.Version < 3 {
			path := filepath.Clean(journal.Path)
			key := workbuddyPathKey(path)
			if path != "." && !seen[key] {
				targets = append(targets, workbuddyConfigTarget{Name: workbuddyTargetName(path), Path: path})
				seen[key] = true
			}
		} else {
			for name, state := range journal.Targets {
				path := filepath.Clean(state.Path)
				key := workbuddyPathKey(path)
				if path != "." && !seen[key] {
					targets = append(targets, workbuddyConfigTarget{Name: name, Path: path})
					seen[key] = true
				}
			}
		}
	}
	return targets
}

func (a *App) validateWorkBuddyJournalTargets(journal *workbuddyConfigJournal) error {
	if journal == nil {
		return nil
	}
	allowed := map[string]string{}
	if configured := a.explicitWorkBuddyDataDir(); configured != "" {
		path := filepath.Join(configured, "models.json")
		allowed[workbuddyPathKey(path)] = workbuddyTargetName(path)
	} else {
		allowed[workbuddyPathKey(filepath.Join(a.options.Home, ".workbuddy-ai", "models.json"))] = workbuddyInternational
		allowed[workbuddyPathKey(filepath.Join(a.options.Home, ".workbuddy", "models.json"))] = workbuddyDomestic
	}
	if journal.Version < 3 {
		if allowed[workbuddyPathKey(journal.Path)] == "" {
			return errors.New("WorkBuddy ownership journal does not match the active configuration")
		}
		return nil
	}
	for name, target := range journal.Targets {
		if expected := allowed[workbuddyPathKey(target.Path)]; expected == "" || expected != name {
			return errors.New("WorkBuddy multi-profile ownership journal does not match the active configuration")
		}
	}
	return nil
}

func (a *App) workbuddyDataDir() string {
	if targets := a.discoveredWorkBuddyTargets(); len(targets) > 0 {
		return filepath.Dir(targets[0].Path)
	}
	return filepath.Join(a.options.Home, ".workbuddy-ai")
}

func validateWorkBuddyTargetPath(path string) error {
	parent := filepath.Dir(path)
	if info, err := os.Lstat(parent); err == nil {
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("WorkBuddy profile directory is redirected")
		}
		// macOS exposes trusted temporary/home ancestors through aliases such as
		// /var -> /private/var. Resolve the ancestor first, then require only the
		// profile directory's final component to remain in place. This still
		// rejects a .workbuddy symlink or Windows junction without rejecting the
		// platform's canonical ancestor aliases.
		resolvedAncestor, ancestorErr := filepath.EvalSymlinks(filepath.Dir(parent))
		resolved, resolveErr := filepath.EvalSymlinks(parent)
		expected := filepath.Join(resolvedAncestor, filepath.Base(parent))
		if ancestorErr != nil || resolveErr != nil || !workbuddySamePath(resolved, expected) {
			return errors.New("WorkBuddy profile directory is redirected")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("WorkBuddy models.json is redirected")
		}
		resolvedParent, parentErr := filepath.EvalSymlinks(parent)
		resolved, resolveErr := filepath.EvalSymlinks(path)
		expected := filepath.Join(resolvedParent, filepath.Base(path))
		if parentErr != nil || resolveErr != nil || !workbuddySamePath(resolved, expected) {
			return errors.New("WorkBuddy models.json is redirected")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (a *App) workbuddyConfigPath() string {
	return filepath.Join(a.workbuddyDataDir(), "models.json")
}

func (a *App) workbuddyJournalPath() string { return a.path("workbuddy-config-state.json") }

func (a *App) workbuddyGatewayURL() string {
	return fmt.Sprintf("http://127.0.0.1:%d/v1", a.options.Ports.WorkBuddy)
}
