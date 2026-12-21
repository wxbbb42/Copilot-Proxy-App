package bridge

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"runtime"
	"sort"
	"strings"
	"time"

	configfile "github.com/wxbbb42/Copilot-Proxy-App/internal/config"
	catalog "github.com/wxbbb42/Copilot-Proxy-App/internal/models"
	"github.com/wxbbb42/Copilot-Proxy-App/internal/providers"
	"github.com/wxbbb42/Copilot-Proxy-App/internal/providers/antigravity"
	"github.com/wxbbb42/Copilot-Proxy-App/internal/providers/claude"
	"github.com/wxbbb42/Copilot-Proxy-App/internal/providers/codex"
	"github.com/wxbbb42/Copilot-Proxy-App/internal/providers/grok"
	"github.com/wxbbb42/Copilot-Proxy-App/internal/providers/workbuddy"
)

const modelRefreshInterval = 6 * time.Hour

// Published results are immutable. Reset the entire state on account changes.
type refreshState struct {
	reopen   map[string]bool
	id       string
	running  bool
	next     int64
	summary  string
	added    map[string]int
	baseline map[string]picker
	unseen   map[string]map[string]bool
}
type picker struct {
	ids    map[string]string
	digest string
}
type refreshCatalogKey struct{}

func writeCatalogChange(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	old, err := configfile.ReadOptional(path)
	if err != nil || bytes.Equal(data, old) {
		return err
	}
	return configfile.WriteAtomic(path, data)
}

func (s session) enabled(id string) bool {
	switch id {
	case "codex":
		return s.Codex
	case "claude":
		return s.Claude
	case "grok":
		return s.Grok
	case "antigravity":
		return s.Antigravity
	case "workbuddy":
		return s.WorkBuddy
	}
	return false
}

func (a *App) modelRefreshStatus() object {
	a.mu.RLock()
	defer a.mu.RUnlock()
	r := a.modelRefresh
	return object{"id": r.id, "running": r.running, "summary": r.summary, "added": r.added, "reopen": r.reopen}
}

// Use wall time so the first watcher tick after sleep catches up. Manual
// requests bypass the discovery cache and join a refresh already in flight.
func (a *App) scheduleModelRefresh(manual bool) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.state
	r := &a.modelRefresh
	if !a.stateReady || s.Token == "" || a.passiveSession || a.ctx.Err() != nil {
		return "", errors.New("Connect to GitHub Copilot first.")
	}
	if r.running || !manual && time.Now().Unix() < r.next {
		return r.id, nil
	}
	if !s.Codex && !s.Claude && !s.Grok && !s.Antigravity && !s.WorkBuddy {
		return "", errors.New("Enable a bridge to refresh its models.")
	}
	r.id = rand.Text()
	r.running = true
	id := r.id
	// Stop cancels the context under this same lock before waiting for workers.
	a.wg.Add(1)
	go a.runModelRefresh(id, manual, a.accountGeneration, a.rawModels, *r)
	return id, nil
}

func (a *App) runModelRefresh(id string, manual bool, generation uint64, prior []object, previous refreshState) {
	reopen := maps.Clone(previous.reopen)
	if reopen == nil {
		reopen = map[string]bool{}
	}
	baseline := previous.baseline
	unseen := previous.unseen
	defer a.wg.Done()
	next := modelRefreshInterval
	summary := "Could not get the Copilot model list. Existing models were kept."
	added := previous.added
	defer func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.modelRefresh.id == id && a.accountGeneration == generation {
			a.modelRefresh = refreshState{id: id, next: time.Now().Add(next).Unix(), summary: summary, added: added, baseline: baseline, unseen: unseen, reopen: reopen}
		}
	}()
	// Startup can reuse the list just fetched by injection. Later wall-clock
	// deadlines force discovery even if a long system sleep paused the monotonic clock.
	raw, err := a.discoverStrict(a.ctx, manual || previous.next != 0)
	if err != nil || len(raw) == 0 {
		next = 15 * time.Minute
		return
	}

	// Pin one successful discovery for all profile writers. Keep HTTP and
	// asynchronous Codex validation outside the configuration action lock.
	// An existing startup round may already be checking the same models.
	// Do not cancel its in-flight requests and bill them twice.
	running, _ := a.models.currentRound()
	if running != nil {
		select {
		case <-running:
		case <-a.ctx.Done():
			return
		}
	}
	a.actions.Lock()
	a.mu.RLock()
	s := a.state
	current := a.accountGeneration == generation && a.modelRefresh.id == id && a.ctx.Err() == nil
	a.mu.RUnlock()
	if !current {
		a.actions.Unlock()
		return
	}
	ctx := context.WithValue(a.ctx, refreshCatalogKey{}, raw)
	results := map[string]string{}
	after := map[string]picker{}
	before := maps.Clone(baseline)
	if before == nil {
		before = map[string]picker{}
	}
	var done chan struct{}
	var round uint64
	for _, p := range providers.All() {
		if !s.enabled(p.ID) {
			continue
		}
		if _, ok := before[p.ID]; !ok {
			if p.ID == "codex" {
				before[p.ID] = pickerFor(p.ID, a.models.visible())
			} else if prior != nil {
				before[p.ID] = pickerFor(p.ID, prior)
			}
		}
		if p.ID == "codex" {
			// An empty provider slice can reflect a partial service outage.
			// Preserve the last working picker instead of publishing an empty one.
			if len(codex.SelectModels(raw)) == 0 && len(before[p.ID].ids) > 0 {
				results[p.ID] = "No compatible models returned · Previous list kept"
				continue
			}
			if err := a.models.startRound(ctx, false, raw, manual); err != nil {
				results[p.ID] = "Check interrupted"
				continue
			}
			done, round = a.models.currentRound()
			continue
		}
		view := pickerFor(p.ID, raw)
		if len(view.ids) == 0 {
			results[p.ID] = "No compatible models"
			continue
		}
		note, err := a.refreshProfile(ctx, p.ID, raw)
		if err != nil {
			results[p.ID] = "Could not update profile"
			next = 15 * time.Minute
			continue
		}
		results[p.ID] = note
		after[p.ID] = view
	}
	a.actions.Unlock()
	if done != nil {
		select {
		case <-done:
		case <-a.ctx.Done():
			return
		}
		view, note := a.models.refreshResult(round)
		if view.ids != nil {
			after["codex"] = view
		}
		results["codex"] = note
	}
	summary, added, unseen = refreshSummary(s, before, after, results, previous.unseen, manual, reopen)
	baseline = after
}

func (m *modelRegistry) currentRound() (chan struct{}, uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.roundDone, m.generation
}
func (m *modelRegistry) refreshResult(round uint64) (picker, string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.generation != round {
		return picker{}, "Check interrupted"
	}
	if m.catalogErr != nil {
		return picker{}, "Could not save catalog"
	}
	pending, rejected := 0, 0
	for _, r := range m.records {
		if r.State == "unavailable" {
			rejected++
		}
		if r.State == "unknown" || r.State == "verified" && r.Validated != r.Signature {
			pending++
		}
	}
	var issues []string
	if pending > 0 {
		issues = append(issues, fmt.Sprintf("%d unverified", pending))
	}
	if rejected > 0 {
		issues = append(issues, fmt.Sprintf("%d unavailable", rejected))
	}
	return pickerFor("codex", m.visibleLocked()), strings.Join(issues, ", ")
}

func refreshSummary(s session, before, after map[string]picker, results map[string]string, prior map[string]map[string]bool, manual bool, reopen map[string]bool) (string, map[string]int, map[string]map[string]bool) {
	added := map[string]int{}
	unseen := map[string]map[string]bool{}
	lines := []string{}
	for _, p := range providers.All() {
		if !s.enabled(p.ID) {
			continue
		}
		note := results[p.ID]
		old, known := before[p.ID]
		if v, ok := after[p.ID]; ok {
			var names []string
			fresh := map[string]bool{}
			if known {
				for k, label := range v.ids {
					if _, ok := old.ids[k]; !ok || prior[p.ID][k] {
						fresh[k] = true
						names = append(names, label)
					}
				}
			}
			sort.Strings(names)
			text := fmt.Sprintf("%d available", len(v.ids))
			if len(names) > 0 {
				added[p.ID] = len(names)
				if !manual {
					unseen[p.ID] = fresh
				}
				text += fmt.Sprintf(" (+%d new)", len(names))
			}
			if known && (v.digest != old.digest || len(names) > 0) && p.ID != "workbuddy" && note != "On next launch" && note != "Gateway only" {
				reopen[p.ID] = true
			}
			if reopen[p.ID] {
				if p.ID == "antigravity" {
					text += " · Reopen the managed window only"
				} else {
					text += " · Reopen if running"
				}
				if manual {
					delete(reopen, p.ID)
				}
			}
			if note != "" {
				text += " · " + note
			}
			if len(names) > 0 {
				shown := strings.Join(names[:min(3, len(names))], ", ")
				if len(names) > 3 {
					shown += "…"
				}
				text += "\n    " + shown
			}
			note = text
		} else if known {
			after[p.ID] = old
			unseen[p.ID] = prior[p.ID]
		}
		lines = append(lines, p.Name+" — "+note)
	}
	if len(lines) == 0 {
		return "No bridges are enabled.", added, unseen
	}
	return strings.Join(lines, "\n"), added, unseen
}

func (a *App) refreshProfile(ctx context.Context, id string, raw []object) (string, error) {
	switch id {
	case "claude":
		var applied bool
		claudeDesktopMu.Lock()
		err := a.updateClaudeDesktopLocked(claude.BuildRoutes(raw), true, &applied)
		claudeDesktopMu.Unlock()
		if !applied && err == nil {
			return "Gateway only", nil
		}
		return "", err
	case "antigravity":
		return "", a.injectAntigravity(ctx)
	case "workbuddy":
		return "Hot reload", a.injectWorkBuddy(ctx)
	case "grok":
		// Never create a new desktop profile through a background check.
		root := "grok-desktop"
		if runtime.GOOS == "windows" {
			root = "grok-build-desktop"
		}
		if _, err := os.Lstat(a.path(root)); os.IsNotExist(err) {
			return "On next launch", nil
		} else if err != nil {
			return "", err
		}
		if runtime.GOOS == "windows" {
			_, _, _, err := a.PrepareGrokBuildProfile(ctx)
			return "", err
		}
		_, _, err := a.PrepareGrokProfile(ctx)
		return "", err
	}
	return "", errors.New("unknown bridge")
}

// Compare actual picker projections. Effort variants and Fast aliases are
// capabilities, not additional upstream models.
func pickerFor(id string, raw []object) picker {
	v := picker{ids: map[string]string{}}
	rows := []string{}
	add := func(key, label string, row any) {
		if key != "" {
			if label == "" {
				label = key
			}
			label = strings.Join(strings.Fields(label), " ")
			if runes := []rune(label); len(runes) > 48 {
				label = string(runes[:47]) + "…"
			}
			v.ids[key] = label
			rows = append(rows, catalog.Digest(row))
		}
	}
	switch id {
	case "claude":
		for _, entry := range claudeDesktopModels(claude.BuildRoutes(raw)) {
			add(str(obj(entry)["name"]), str(obj(entry)["labelOverride"]), entry)
		}
	case "workbuddy":
		for _, m := range workbuddy.Models(raw) {
			add(m.ID, m.Name, m)
		}
	case "grok":
		for _, m := range grok.SelectModels(raw) {
			add(str(m["id"]), str(m["name"]), m)
		}
	case "antigravity":
		for _, m := range antigravity.Models(raw) {
			add(str(m.Model["id"]), str(m.Model["name"]), m)
		}
	case "codex":
		for _, m := range raw {
			key := str(m["id"])
			if catalog.FastBaseID(key) == "" {
				m = clone(m)
				delete(obj(m[codex.VerifiedField]), "checkedAt")
				add(key, str(m["name"]), m)
			}
		}
	}
	sort.Strings(rows)
	v.digest = catalog.Digest(rows)
	return v
}
