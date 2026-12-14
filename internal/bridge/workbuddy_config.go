package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	configfile "github.com/wxbbb42/Copilot-Proxy-App/internal/config"
	catalog "github.com/wxbbb42/Copilot-Proxy-App/internal/models"
	wbmodel "github.com/wxbbb42/Copilot-Proxy-App/internal/providers/workbuddy"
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
	return str(obj(value)[wbmodel.OwnerField]) == wbmodel.OwnerValue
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

func (a *App) workbuddyCatalog(raw []object) ([]wbmodel.Model, error) {
	models := wbmodel.Models(raw)
	journal, err := readWorkBuddyJournal(a.workbuddyJournalPath())
	if err != nil {
		return nil, err
	}
	if err := a.validateWorkBuddyJournalTargets(journal); err != nil {
		return nil, err
	}
	if journal == nil || journal.Version < 2 {
		return models, nil
	}
	if journal.Gateway != a.workbuddyGatewayURL() {
		return nil, errors.New("WorkBuddy ownership journal does not match the active configuration")
	}
	return wbmodel.AssignWorkBuddyClientIDs(models, journal.Routes)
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

func cloneWorkBuddyEntries(entries []object) []object {
	if entries == nil {
		return nil
	}
	cloned := make([]object, len(entries))
	for index, entry := range entries {
		cloned[index] = clone(entry)
	}
	return cloned
}

func stabilizeWorkBuddyEntries(entries []object, documents map[string]workbuddyDocument, persistedRoutes map[string]string) ([]object, error) {
	prepared := cloneWorkBuddyEntries(entries)
	if prepared == nil {
		return nil, nil
	}
	occupied := map[string]bool{}
	for _, document := range documents {
		for _, value := range document.models {
			if !workbuddyOwned(value) {
				if id := workbuddyModelID(value); id != "" {
					occupied[id] = true
				}
			}
		}
	}
	seen := map[string]bool{}
	for _, entry := range prepared {
		id := workbuddyModelID(entry)
		upstream := strings.TrimSpace(str(entry[wbmodel.UpstreamField]))
		if id == "" || upstream == "" || seen[id] {
			return nil, errors.New("Bifröst generated an invalid WorkBuddy model ID")
		}
		if occupied[id] {
			if persistedRoutes[id] != "" {
				return nil, fmt.Errorf("WorkBuddy model %q is already owned by the user in another edition", id)
			}
			id = wbmodel.WorkbuddyAliasFallback(id, upstream, occupied)
			entry["id"], entry["name"] = id, id
			entry["relatedModels"] = object{"lite": id, "reasoning": id}
		}
		seen[id], occupied[id] = true, true
	}
	return prepared, nil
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

func updateWorkBuddyDocument(document workbuddyDocument, entries []object, gateway string, journal *workbuddyConfigJournal) (workbuddyDocument, bool, error) {
	removed := []string{}
	kept := make([]any, 0, len(document.models)+len(entries))
	oldOwned := map[string]object{}
	var encryptedKey any
	desiredKeyHash := ""
	if len(entries) > 0 {
		if key := str(entries[0]["apiKey"]); key != "" {
			desiredKeyHash = catalog.Digest(key)
		}
	}
	keyRotated := journal != nil && journal.KeyHash != "" && desiredKeyHash != "" && desiredKeyHash != journal.KeyHash
	for _, value := range document.models {
		model := obj(value)
		if !workbuddyOwned(model) {
			kept = append(kept, value)
			continue
		}
		id := workbuddyModelID(model)
		if str(model["url"]) != gateway {
			return document, false, fmt.Errorf("WorkBuddy model %q was edited outside Bifröst", id)
		}
		if journal != nil {
			if expected := journal.Entries[id]; expected != "" && expected != workbuddyEntryDigest(model) {
				return document, false, fmt.Errorf("WorkBuddy model %q was edited outside Bifröst", id)
			}
			if journal.KeyHash != "" && !workbuddyEncryptedKey(model["apiKey"]) {
				key := str(model["apiKey"])
				if (key == "" || catalog.Digest(key) != journal.KeyHash) && !keyRotated {
					return document, false, fmt.Errorf("WorkBuddy model %q local key was edited outside Bifröst", id)
				}
			}
		}
		removed = append(removed, id)
		oldOwned[id] = model
		if encryptedKey == nil && workbuddyEncryptedKey(model["apiKey"]) {
			encryptedKey = model["apiKey"]
		}
	}
	if journal != nil {
		for id := range journal.Entries {
			if oldOwned[id] == nil {
				return document, false, fmt.Errorf("WorkBuddy model %q was removed outside Bifröst", id)
			}
		}
	}
	if entries == nil && len(removed) == 0 {
		return document, false, nil
	}
	ids := map[string]bool{}
	occupied := map[string]bool{}
	for _, value := range kept {
		if id := workbuddyModelID(value); id != "" {
			occupied[id] = true
		}
	}
	for _, entry := range entries {
		id := workbuddyModelID(entry)
		if id == "" || ids[id] {
			return document, false, errors.New("Bifröst generated an invalid WorkBuddy model ID")
		}
		if occupied[id] {
			if journal != nil && journal.Routes[id] != "" {
				return document, false, fmt.Errorf("WorkBuddy model %q is already owned by the user", id)
			}
			upstream := str(entry[wbmodel.UpstreamField])
			if upstream == "" {
				return document, false, errors.New("Bifröst generated a WorkBuddy model without an upstream ID")
			}
			id = wbmodel.WorkbuddyAliasFallback(id, upstream, occupied)
			entry["id"], entry["name"] = id, id
			entry["relatedModels"] = object{"lite": id, "reasoning": id}
		}
		ids[id], occupied[id] = true, true
		if !keyRotated {
			if previous := oldOwned[id]; previous != nil && workbuddyEncryptedKey(previous["apiKey"]) {
				entry["apiKey"] = previous["apiKey"]
			} else if encryptedKey != nil {
				entry["apiKey"] = encryptedKey
			}
		}
		kept = append(kept, entry)
	}
	document.models = kept
	// A missing or empty allow-list means "show everything" and must stay that
	// way. If the user already has a non-empty allow-list, keep it in sync only
	// for Bifröst-owned IDs so managed models remain visible without hiding any
	// personal or official model.
	if !document.array && document.root != nil {
		if available, ok := document.root["availableModels"].([]any); ok && len(available) > 0 {
			next := []any{}
			for _, value := range available {
				id, stringID := value.(string)
				if stringID && contains(removed, id) && !ids[id] {
					continue
				}
				next = append(next, value)
			}
			for _, entry := range entries {
				id := workbuddyModelID(entry)
				present := false
				for _, value := range next {
					present = present || str(value) == id
				}
				if !present {
					next = append(next, id)
				}
			}
			document.root["availableModels"] = next
		}
	}
	return document, true, nil
}

func (a *App) updateWorkBuddyConfig(ctx context.Context, entries []object) error {
	journal, err := readWorkBuddyJournal(a.workbuddyJournalPath())
	if err != nil {
		return err
	}
	if err := a.validateWorkBuddyJournalTargets(journal); err != nil {
		return err
	}
	if journal != nil && journal.Gateway != a.workbuddyGatewayURL() {
		return errors.New("WorkBuddy ownership journal does not match the active configuration")
	}
	targets := a.workbuddyConfigTargets(journal)
	if len(targets) == 0 {
		if entries == nil {
			return nil
		}
		return errors.New("no verified WorkBuddy 5.12.3 installation or explicit profile")
	}
	targetNames := map[string]string{}
	for _, target := range targets {
		if previous := targetNames[target.Name]; previous != "" && !workbuddySamePath(previous, target.Path) {
			return errors.New("WorkBuddy ownership journal maps one edition to multiple profiles")
		}
		targetNames[target.Name] = target.Path
		if err := validateWorkBuddyTargetPath(target.Path); err != nil {
			return err
		}
	}
	if entries == nil && journal == nil {
		anyConfig := false
		for _, target := range targets {
			anyConfig = anyConfig || workbuddyPathExists(target.Path)
		}
		if !anyConfig {
			return nil
		}
	}
	return withWorkBuddyLocks(ctx, targets, func() error {
		for _, target := range targets {
			if err := validateWorkBuddyTargetPath(target.Path); err != nil {
				return err
			}
		}
		journalPath := a.workbuddyJournalPath()
		journalBefore, err := configfile.ReadOptional(journalPath)
		if err != nil {
			return err
		}
		// Re-read after acquiring every target lock so an external journal edit
		// cannot redirect a transaction that was planned from stale ownership.
		lockedJournal, err := readWorkBuddyJournal(journalPath)
		if err != nil {
			return err
		}
		if (journal == nil) != (lockedJournal == nil) || (journal != nil && !bytes.Equal(jsonBytes(journal), jsonBytes(lockedJournal))) {
			return errors.New("WorkBuddy ownership journal changed during update")
		}

		before := map[string][]byte{}
		documents := map[string]workbuddyDocument{}
		for _, target := range targets {
			data, readErr := configfile.ReadOptional(target.Path)
			if readErr != nil {
				return readErr
			}
			document, decodeErr := readWorkBuddyDocument(data)
			if decodeErr != nil {
				return decodeErr
			}
			before[target.Path], documents[target.Path] = data, document
		}

		var persistedRoutes map[string]string
		if journal != nil && journal.Version >= 2 {
			persistedRoutes = journal.Routes
		}
		prepared, err := stabilizeWorkBuddyEntries(entries, documents, persistedRoutes)
		if err != nil {
			return err
		}
		desiredKeyHash := ""
		if len(prepared) > 0 {
			if key := str(prepared[0]["apiKey"]); key != "" {
				desiredKeyHash = catalog.Digest(key)
			}
		}
		encoded := map[string][]byte{}
		changed := map[string]bool{}
		for _, target := range targets {
			document, didChange, updateErr := updateWorkBuddyDocument(
				documents[target.Path], cloneWorkBuddyEntries(prepared), a.workbuddyGatewayURL(), workbuddyJournalForTarget(journal, target))
			if updateErr != nil {
				return updateErr
			}
			documents[target.Path] = document
			changed[target.Path] = didChange
			if didChange {
				encoded[target.Path], err = marshalWorkBuddyDocument(document)
				if err != nil {
					return err
				}
			}
		}

		var nextJournal *workbuddyConfigJournal
		if prepared != nil {
			nextJournal = &workbuddyConfigJournal{
				Version: 3,
				Gateway: a.workbuddyGatewayURL(),
				Routes:  map[string]string{},
				Targets: map[string]workbuddyTargetJournal{},
			}
			for _, entry := range prepared {
				client := workbuddyModelID(entry)
				upstream := strings.TrimSpace(str(entry[wbmodel.UpstreamField]))
				if client == "" || upstream == "" {
					return errors.New("Bifröst generated an incomplete WorkBuddy model route")
				}
				nextJournal.Routes[client] = upstream
			}
			for _, target := range targets {
				targetState := workbuddyTargetJournal{Path: target.Path, KeyHash: desiredKeyHash, Entries: map[string]string{}}
				if targetState.KeyHash == "" {
					if previous := workbuddyJournalForTarget(journal, target); previous != nil {
						targetState.KeyHash = previous.KeyHash
					}
				}
				for _, value := range documents[target.Path].models {
					if !workbuddyOwned(value) {
						continue
					}
					model := obj(value)
					client := workbuddyModelID(model)
					if nextJournal.Routes[client] == "" {
						return fmt.Errorf("WorkBuddy target %q contains an unexpected managed model %q", target.Name, client)
					}
					targetState.Entries[client] = workbuddyEntryDigest(model)
				}
				if len(targetState.Entries) != len(nextJournal.Routes) {
					return fmt.Errorf("WorkBuddy target %q has an incomplete managed model set", target.Name)
				}
				nextJournal.Targets[target.Name] = targetState
			}
		}

		journalAfter, err := marshalWorkBuddyJournal(nextJournal)
		if err != nil {
			return err
		}
		return publishWorkBuddyTransaction(targets, changed, encoded, before, journalPath, journalBefore, journalAfter, configfile.WriteAtomic)
	})
}

func (a *App) WorkBuddyGatewayKey() (string, error) {
	return a.localGatewayKey("workbuddy-gateway.key", true)
}

func (a *App) injectWorkBuddy(parent context.Context) error {
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	raw, err := a.discoverStrict(ctx, false)
	if err != nil {
		return err
	}
	key, err := a.WorkBuddyGatewayKey()
	if err != nil {
		return err
	}
	models, err := a.workbuddyCatalog(raw)
	if err != nil {
		return err
	}
	entries, err := wbmodel.ConfigEntries(models, a.workbuddyGatewayURL(), key)
	if err != nil {
		return err
	}
	return a.updateWorkBuddyConfig(ctx, entries)
}

func (a *App) restoreWorkBuddy() error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return a.updateWorkBuddyConfig(ctx, nil)
}

func workbuddyDesktopSupported() bool { return runtime.GOOS == "darwin" || runtime.GOOS == "windows" }
