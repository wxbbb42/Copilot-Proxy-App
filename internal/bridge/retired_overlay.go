package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	configfile "github.com/wxbbb42/Copilot-Proxy-App/internal/config"
	catalog "github.com/wxbbb42/Copilot-Proxy-App/internal/models"
)

// The additive models.json ownership algorithm is adapted from CC Switch's
// MIT-licensed workbuddy_config.rs (see THIRD_PARTY_NOTICES.md). Current
// WorkBuddy AI and domestic WorkBuddy releases use independent product
// directories but accept the same array/object model shapes and hot-reload
// their respective files.

type workbuddyDocument struct {
	array  bool
	root   object
	models []any
}

const (
	workbuddyInternational = "international"
	workbuddyDomestic      = "domestic"
	workbuddyCustom        = "custom"
)

type workbuddyConfigTarget struct {
	Name string
	Path string
}

type workbuddyTargetJournal struct {
	Path    string            `json:"path"`
	KeyHash string            `json:"keyHash,omitempty"`
	Entries map[string]string `json:"entries"`
}

type workbuddyConfigJournal struct {
	Version int                               `json:"version"`
	Path    string                            `json:"path,omitempty"`
	Gateway string                            `json:"gateway"`
	KeyHash string                            `json:"keyHash,omitempty"`
	Entries map[string]string                 `json:"entries,omitempty"`
	Routes  map[string]string                 `json:"routes,omitempty"`
	Targets map[string]workbuddyTargetJournal `json:"targets,omitempty"`
}

func readWorkBuddyDocument(data []byte) (workbuddyDocument, error) {
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}))
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return workbuddyDocument{array: true, models: []any{}}, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return workbuddyDocument{}, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return workbuddyDocument{}, errors.New("unexpected data after WorkBuddy models.json")
	}
	switch value := value.(type) {
	case []any:
		return workbuddyDocument{array: true, models: value}, nil
	case object:
		models := []any{}
		if raw, exists := value["models"]; exists && raw != nil {
			var ok bool
			models, ok = raw.([]any)
			if !ok {
				return workbuddyDocument{}, errors.New("WorkBuddy models.json models must be an array")
			}
		}
		return workbuddyDocument{root: value, models: models}, nil
	default:
		return workbuddyDocument{}, errors.New("WorkBuddy models.json must be an array or object")
	}
}

func workbuddyModelID(value any) string { return strings.TrimSpace(str(obj(value)["id"])) }
func workbuddyOwned(value any) bool {
	return str(obj(value)["KOBASHI_WORKBUDDY_OWNER"]) == "v1"
}

func workbuddyEncryptedKey(value any) bool {
	v := obj(value)
	return number(v["$wbEncrypted"]) == 1 && str(v["envelope"]) != ""
}

func workbuddyEntryDigest(value object) string {
	copy := clone(value)
	// WorkBuddy may replace the local plaintext key with a private encrypted
	// envelope. That is an expected at-rest transformation, not an external edit.
	delete(copy, "apiKey")
	return catalog.Digest(copy)
}

func readWorkBuddyJournal(path string) (*workbuddyConfigJournal, error) {
	data, err := configfile.ReadOptional(path)
	if err != nil || data == nil {
		return nil, err
	}
	var journal workbuddyConfigJournal
	if err := json.Unmarshal(data, &journal); err != nil {
		return nil, err
	}
	if journal.Gateway == "" {
		return nil, errors.New("invalid WorkBuddy ownership journal")
	}
	switch journal.Version {
	case 1, 2:
		if journal.Path == "" || journal.Entries == nil {
			return nil, errors.New("invalid WorkBuddy ownership journal")
		}
	case 3:
		if len(journal.Targets) == 0 || journal.Routes == nil {
			return nil, errors.New("invalid WorkBuddy multi-profile ownership journal")
		}
		paths := map[string]bool{}
		for name, target := range journal.Targets {
			clean := filepath.Clean(target.Path)
			key := workbuddyPathKey(clean)
			if strings.TrimSpace(name) == "" || clean == "." || !strings.EqualFold(filepath.Base(clean), "models.json") || target.Entries == nil || paths[key] {
				return nil, errors.New("invalid WorkBuddy multi-profile target journal")
			}
			paths[key] = true
			if len(target.Entries) != len(journal.Routes) {
				return nil, errors.New("incomplete WorkBuddy multi-profile route journal")
			}
			for client := range target.Entries {
				if strings.TrimSpace(journal.Routes[client]) == "" {
					return nil, errors.New("incomplete WorkBuddy multi-profile route journal")
				}
			}
		}
	default:
		return nil, errors.New("invalid WorkBuddy ownership journal")
	}
	if journal.Version == 2 {
		if journal.Routes == nil || len(journal.Routes) != len(journal.Entries) {
			return nil, errors.New("invalid WorkBuddy model route journal")
		}
		for client := range journal.Entries {
			if strings.TrimSpace(journal.Routes[client]) == "" {
				return nil, errors.New("incomplete WorkBuddy model route journal")
			}
		}
	}
	return &journal, nil
}

func workbuddyJournalForTarget(journal *workbuddyConfigJournal, target workbuddyConfigTarget) *workbuddyConfigJournal {
	if journal == nil {
		return nil
	}
	if journal.Version < 3 {
		if !workbuddySamePath(journal.Path, target.Path) {
			return nil
		}
		return journal
	}
	state, ok := journal.Targets[target.Name]
	if !ok || !workbuddySamePath(state.Path, target.Path) {
		for _, candidate := range journal.Targets {
			if workbuddySamePath(candidate.Path, target.Path) {
				state, ok = candidate, true
				break
			}
		}
	}
	if !ok {
		return nil
	}
	return &workbuddyConfigJournal{
		Version: 2,
		Path:    state.Path,
		Gateway: journal.Gateway,
		KeyHash: state.KeyHash,
		Entries: state.Entries,
		Routes:  journal.Routes,
	}
}

func marshalWorkBuddyDocument(document workbuddyDocument) ([]byte, error) {
	var value any
	if document.array {
		value = document.models
	} else {
		if document.root == nil {
			document.root = object{}
		}
		document.root["models"] = document.models
		value = document.root
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func (a *App) explicitWorkBuddyDataDir() string {
	if home, err := os.UserHomeDir(); err != nil || !workbuddySamePath(home, a.options.Home) {
		return ""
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

func (a *App) workbuddyJournalPath() string { return a.path("workbuddy-config-state.json") }

// Upgrade-only cleanup. No discovery, new registrations or profile creation.
func (a *App) retireWorkBuddy() error {
	path := a.workbuddyJournalPath()
	before, err := configfile.ReadOptional(path)
	if err != nil || before == nil {
		return err
	}
	if info, e := os.Lstat(path); e != nil || !info.Mode().IsRegular() {
		return errors.New("invalid legacy ownership file")
	}
	journal, err := readWorkBuddyJournal(path)
	if err != nil {
		return err
	}
	if journal == nil || journal.Gateway != fmt.Sprintf("http://127.0.0.1:%d/v1", a.options.Ports.Codex+5) {
		return errors.New("unexpected retired gateway journal")
	}
	if err = a.validateWorkBuddyJournalTargets(journal); err != nil {
		return err
	}
	targets := []workbuddyConfigTarget{}
	if journal.Version < 3 {
		targets = append(targets, workbuddyConfigTarget{workbuddyTargetName(journal.Path), journal.Path})
	} else {
		for name, state := range journal.Targets {
			targets = append(targets, workbuddyConfigTarget{name, state.Path})
		}
	}
	for _, target := range targets {
		if err := validateWorkBuddyTargetPath(target.Path); err != nil {
			return err
		}
		if _, err := os.Lstat(target.Path); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(a.ctx, 3*time.Second)
	defer cancel()
	return withWorkBuddyLocks(ctx, targets, func() error {
		orig, out, changed := map[string][]byte{}, map[string][]byte{}, map[string]bool{}
		for _, target := range targets {
			if err := validateWorkBuddyTargetPath(target.Path); err != nil {
				return err
			}
			data, err := os.ReadFile(target.Path)
			if err != nil {
				return err
			}
			doc, err := readWorkBuddyDocument(data)
			if err != nil {
				return err
			}
			record := workbuddyJournalForTarget(journal, target)
			if record == nil {
				return errors.New("missing ownership record")
			}
			removed := map[string]bool{}
			kept := []any{}
			for _, item := range doc.models {
				id := workbuddyModelID(item)
				digest, listed := record.Entries[id]
				if !listed {
					kept = append(kept, item)
					continue
				}
				model := obj(item)
				if removed[id] || !workbuddyOwned(item) || str(model["url"]) != journal.Gateway || workbuddyEntryDigest(model) != digest ||
					(record.KeyHash != "" && !workbuddyEncryptedKey(model["apiKey"]) && catalog.Digest(str(model["apiKey"])) != record.KeyHash) {
					return errors.New("WorkBuddy model changed externally; preserved its configuration")
				}
				removed[id] = true
			}
			if len(removed) != len(record.Entries) {
				return errors.New("WorkBuddy models changed externally; preserved its configuration")
			}
			doc.models = kept
			if available, ok := doc.root["availableModels"].([]any); ok && len(available) > 0 {
				next := []any{}
				for _, v := range available {
					if !removed[str(v)] {
						next = append(next, v)
					}
				}
				doc.root["availableModels"] = next
			}
			orig[target.Path] = data
			changed[target.Path] = len(removed) > 0
			out[target.Path], err = marshalWorkBuddyDocument(doc)
			if err != nil {
				return err
			}
		}
		for name, data := range orig {
			if current, e := os.ReadFile(name); e != nil || !bytes.Equal(current, data) {
				return errors.New("models changed during cleanup")
			}
		}
		if current, e := os.ReadFile(path); e != nil || !bytes.Equal(current, before) {
			return errors.New("journal changed during cleanup")
		}
		return publishWorkBuddyTransaction(targets, changed, out, orig, path, before, nil, configfile.WriteAtomic)
	})
}
