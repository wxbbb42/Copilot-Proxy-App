package bridge

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sort"
	"sync"
	"time"

	configfile "github.com/wxbbb42/Copilot-Proxy-App/internal/config"
	catalog "github.com/wxbbb42/Copilot-Proxy-App/internal/models"
	codexmodel "github.com/wxbbb42/Copilot-Proxy-App/internal/providers/codex"
)

type modelEntry struct {
	Model       object `json:"model"`
	Native      object `json:"native"`
	ProbeNative object `json:"probeNative"`
	Signature   string `json:"signature"`
}
type modelRecord struct {
	// A failed or cancelled recheck must not bless the new capability signature.
	Validated      string      `json:"validated,omitempty"`
	ID             string      `json:"id"`
	Signature      string      `json:"signature"`
	State          string      `json:"state"`
	Constraints    constraints `json:"constraints"`
	CheckedAt      int64       `json:"checkedAt"`
	CheckedEffort  any         `json:"checkedEffort,omitempty"`
	Reason         any         `json:"reason"`
	VerifiedModel  object      `json:"verifiedModel,omitempty"`
	VerifiedNative object      `json:"verifiedNative"`
	Revision       uint64      `json:"revision,omitempty"`
}
type modelCache struct {
	Version int            `json:"version"`
	Account string         `json:"account"`
	Records []*modelRecord `json:"records"`
	Latest  []modelEntry   `json:"latest"`
}
type modelRegistry struct {
	catalogErr                     error
	roundDone                      chan struct{}
	mu                             sync.Mutex
	wg                             sync.WaitGroup
	app                            *App
	account                        string
	generation                     uint64
	latest                         map[string]modelEntry
	records                        map[string]*modelRecord
	bundled                        []object
	roundCancel                    context.CancelFunc
	sessionStarted, awaitingClient bool
	discoveryDone                  chan struct{}
	active, queued                 int
	semaphore                      chan struct{}
}

func newModelRegistry(a *App) *modelRegistry {
	return &modelRegistry{app: a, latest: map[string]modelEntry{}, records: map[string]*modelRecord{}, semaphore: make(chan struct{}, 2)}
}
func (m *modelRegistry) setAccount(identity string) {
	account := ""
	if identity != "" {
		account = catalog.Digest(identity)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if account == m.account {
		return
	}
	if m.roundCancel != nil {
		m.roundCancel()
	}
	m.account = account
	m.bundled = nil
	m.catalogErr = nil
	m.roundDone = nil
	m.generation++
	m.latest = map[string]modelEntry{}
	m.records = map[string]*modelRecord{}
	m.sessionStarted = false
	m.awaitingClient = false
	m.queued = 0
	if account != "" {
		data, err := configfile.ReadOptional(m.app.path("codex-model-capabilities.json"))
		if err != nil {
			log.Printf("Capability cache: %v", err)
		}
		var cache modelCache
		if data != nil && json.Unmarshal(data, &cache) == nil && cache.Version == 1 && cache.Account == account {
			for _, r := range cache.Records {
				if r.ID != "" && r.Signature != "" && contains([]string{"verified", "unavailable", "unknown"}, r.State) && r.CheckedAt <= time.Now().UnixMilli() {
					if r.Constraints == nil {
						r.Constraints = constraints{}
					}
					m.records[r.ID] = r
				}
			}
			cachedModels := []object{}
			for _, entry := range cache.Latest {
				cachedModels = append(cachedModels, entry.Model)
			}
			eligible := map[string]bool{}
			for _, model := range codexmodel.SelectModels(cachedModels) {
				eligible[str(model["id"])] = true
			}
			for _, entry := range cache.Latest {
				r := m.records[str(entry.Model["id"])]
				if eligible[str(entry.Model["id"])] && r != nil && r.Signature == entry.Signature {
					// v3.2 recorded successful validation before Validated was added.
					if r.Validated == "" && r.State == "verified" && r.Reason == nil && r.CheckedAt > 0 && catalog.Digest(r.VerifiedModel) == catalog.Digest(entry.Model) && catalog.Digest(r.VerifiedNative) == catalog.Digest(entry.Native) {
						r.Validated = r.Signature
					}
					m.latest[r.ID] = entry
				}
			}
		}
	}
	m.persistLocked()
}
func (m *modelRegistry) persistLocked() {
	cache := modelCache{Version: 1, Account: m.account, Records: []*modelRecord{}, Latest: []modelEntry{}}
	for _, entry := range m.latest {
		cache.Latest = append(cache.Latest, entry)
	}
	for _, record := range m.records {
		cache.Records = append(cache.Records, record)
	}
	sort.Slice(cache.Records, func(i, j int) bool { return cache.Records[i].ID < cache.Records[j].ID })
	sort.Slice(cache.Latest, func(i, j int) bool { return str(cache.Latest[i].Model["id"]) < str(cache.Latest[j].Model["id"]) })
	if err := writeCatalogChange(m.app.path("codex-model-capabilities.json"), cache); err != nil {
		log.Printf("Capability cache save: %v", err)
	}
	if m.account != "" {
		catalog := buildCatalog(m.bundled, m.visibleLocked())
		if len(arr(catalog["models"])) == 0 {
			sentinel := fallbackModel("bifrost-no-available-models", "No models available through GitHub Copilot", 1)
			sentinel["visibility"] = "hide"
			sentinel["supported_in_api"] = false
			catalog["models"] = []any{sentinel}
		}
		m.catalogErr = writeCatalogChange(m.app.path("codex-model-catalog.json"), catalog)
		if m.catalogErr != nil {
			log.Printf("Model catalog save: %v", m.catalogErr)
		}
	}
}
func (m *modelRegistry) visibleLocked() []object {
	out := []object{}
	for id, entry := range m.latest {
		r := m.records[id]
		if r == nil || r.State != "verified" {
			continue
		}
		model := r.VerifiedModel
		if model == nil {
			model = entry.Model
		}
		model = clone(model)
		if rule, ok := r.Constraints["reasoning.effort"]; ok {
			support := obj(nested(model, "capabilities", "supports"))
			values := []any{}
			for _, s := range rule {
				values = append(values, s)
			}
			support["reasoning_effort"] = values
		}
		model[codexmodel.VerifiedField] = object{"native": r.VerifiedNative, "constraints": r.Constraints, "checkedAt": r.CheckedAt}
		out = append(out, model)
	}
	sort.SliceStable(out, func(i, j int) bool { return catalog.Less(str(out[i]["id"]), str(out[j]["id"])) })
	return out
}
func (m *modelRegistry) visible() []object {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.visibleLocked()
}
func (m *modelRegistry) status() object {
	m.mu.Lock()
	defer m.mu.Unlock()
	unavailable := 0
	for _, r := range m.records {
		if r.State == "unavailable" {
			unavailable++
		}
	}
	return object{"verified": len(m.visibleLocked()), "discovered": len(m.latest), "checking": m.active, "queued": m.queued, "unavailable": unavailable}
}
func (m *modelRegistry) pause() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.generation++
	m.sessionStarted = false
	m.awaitingClient = false
	m.queued = 0
	if m.roundCancel != nil {
		m.roundCancel()
	}
}
func (m *modelRegistry) token(id string) string {
	e, ok := m.latest[id]
	if !ok {
		return ""
	}
	return fmt.Sprintf("%d:%s", m.generation, e.Signature)
}
func (m *modelRegistry) requestRules(id string) (constraints, string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rules := constraints{}
	if e, ok := m.latest[id]; ok {
		if v := catalog.Efforts(e.Model); len(v) > 0 {
			rules["reasoning.effort"] = v
		}
	}
	if r := m.records[id]; r != nil {
		for k, v := range r.Constraints {
			rules[k] = v
		}
	}
	return rules, m.token(id)
}
func (m *modelRegistry) observe(id, token string, status int, errorBody object, rules constraints) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if token == "" || m.token(id) != token {
		return
	}
	r := m.records[id]
	if r == nil {
		return
	}
	if len(rules) > 0 {
		for k, v := range rules {
			r.Constraints[k] = v
		}
		r.Revision++
	}
	if modelUnavailable(status, errorBody) {
		r.Validated = ""
		r.State = "unavailable"
		r.Reason = "model_unavailable"
		r.Revision++
	}
	m.persistLocked()
}
func (m *modelRegistry) ensureSession(ctx context.Context) error {
	m.mu.Lock()
	if m.sessionStarted {
		done := m.discoveryDone
		m.mu.Unlock()
		if done == nil {
			return nil
		}
		select {
		case <-done:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	m.mu.Unlock()
	return m.beginRound(ctx, true)
}
func (m *modelRegistry) beginRound(waitCtx context.Context, awaiting bool) error {
	return m.startRound(waitCtx, awaiting, nil, false)
}
func (m *modelRegistry) startRound(waitCtx context.Context, awaiting bool, models []object, manual bool) error {
	m.mu.Lock()
	if err := m.app.ctx.Err(); err != nil {
		m.mu.Unlock()
		return err
	}
	if awaiting && m.sessionStarted {
		done := m.discoveryDone
		m.mu.Unlock()
		if done == nil {
			return nil
		}
		select {
		case <-done:
			return nil
		case <-waitCtx.Done():
			return waitCtx.Err()
		}
	}
	if m.roundCancel != nil {
		m.roundCancel()
	}
	m.generation++
	generation := m.generation
	ctx, cancel := context.WithCancel(m.app.ctx)
	m.roundCancel = cancel
	m.sessionStarted = true
	m.awaitingClient = awaiting || (models != nil && m.awaitingClient)
	m.queued = 0
	done := make(chan struct{})
	m.discoveryDone = done
	m.mu.Unlock()
	modelsFromRefresh := models != nil
	var err error
	if models == nil {
		models, err = m.app.discover(ctx, true)
	}
	catalogLoader := m.app.options.NativeCatalog
	if catalogLoader == nil {
		catalogLoader = loadNativeCatalog
	}
	native, nativeErr := catalogLoader(ctx, m.app.options.Home)
	if nativeErr != nil {
		log.Printf("Native Codex catalog unavailable: %v", nativeErr)
	}
	m.mu.Lock()
	close(done)
	if generation != m.generation || m.account == "" || ctx.Err() != nil {
		m.mu.Unlock()
		return ctx.Err()
	}
	if err != nil {
		m.mu.Unlock()
		log.Printf("Model discovery: %v", err)
		return err
	}
	if nativeErr != nil {
		native = m.bundled
	}
	m.bundled = native
	latest := map[string]modelEntry{}
	entries := []modelEntry{}
	for _, model := range codexmodel.SelectModels(models) {
		id := str(model["id"])
		var template object
		for _, n := range native {
			if n["slug"] == id {
				template = n
				break
			}
		}
		caps := object{}
		for _, k := range []string{"id", "version", "vendor", "policy", "supported_endpoints", "capabilities"} {
			if v, ok := model[k]; ok {
				caps[k] = v
			}
		}
		if nativeErr != nil && template == nil {
			template = m.latest[id].Native
		}
		probeNative := template
		if probeNative == nil && catalog.FastBaseID(id) != "" {
			for _, n := range native {
				if n["slug"] == catalog.FastBaseID(id) {
					probeNative = n
					break
				}
			}
		}
		if nativeErr != nil && probeNative == nil {
			probeNative = m.latest[id].ProbeNative
		}
		entry := modelEntry{Model: model, Native: template, ProbeNative: probeNative, Signature: catalog.Digest(object{"protocol": 1, "model": caps, "native": template, "probeNative": probeNative})}
		latest[id] = entry
		previous := m.records[id]
		if previous == nil {
			previous = &modelRecord{ID: id, State: "unknown", Constraints: constraints{}}
			m.records[id] = previous
		}
		if previous.State == "verified" && previous.VerifiedModel == nil {
			previous.VerifiedModel = m.latest[id].Model
			if previous.VerifiedModel == nil {
				previous.VerifiedModel = model
			}
			previous.VerifiedNative = m.latest[id].Native
		}
		// Reuse only completed checks of this exact account and capability set.
		if !manual && previous.Signature == entry.Signature && (previous.State == "unavailable" || previous.Reason != nil && modelsFromRefresh) {
			continue
		}
		if previous.Validated == entry.Signature && previous.State == "verified" {
			previous.VerifiedModel = model
			previous.VerifiedNative = template
			previous.Signature = entry.Signature
			continue
		}
		previous.Signature = entry.Signature
		entries = append(entries, entry)
	}
	m.latest = latest
	for id := range m.records {
		if _, ok := latest[id]; !ok {
			delete(m.records, id)
		}
	}
	m.queued = len(entries)
	m.persistLocked()
	finished := make(chan struct{})
	m.roundDone = finished
	m.wg.Add(1)
	m.mu.Unlock()
	go func() {
		defer m.wg.Done()
		defer close(finished)
		var workers sync.WaitGroup
		for _, entry := range entries {
			select {
			case m.semaphore <- struct{}{}:
			case <-ctx.Done():
				workers.Wait()
				return
			}
			m.mu.Lock()
			if generation != m.generation || ctx.Err() != nil {
				m.mu.Unlock()
				<-m.semaphore
				workers.Wait()
				return
			}
			r := m.records[str(entry.Model["id"])]
			revision := r.Revision
			m.active++
			m.queued--
			m.mu.Unlock()
			workers.Add(1)
			go func() {
				defer workers.Done()
				defer func() { <-m.semaphore }()
				result := m.app.probe(ctx, entry)
				m.mu.Lock()
				defer m.mu.Unlock()
				m.active--
				if generation != m.generation || ctx.Err() != nil {
					return
				}
				r := m.records[str(entry.Model["id"])]
				newEvidence := r.Revision != revision
				if newEvidence && r.State == "unavailable" {
					m.persistLocked()
					return
				}
				if newEvidence {
					for k, v := range r.Constraints {
						result.Constraints[k] = v
					}
				}
				switch result.State {
				case "verified":
					r.State = "verified"
					r.Validated = entry.Signature
					r.Constraints = result.Constraints
					r.CheckedAt = time.Now().UnixMilli()
					r.CheckedEffort = result.CheckedEffort
					r.VerifiedModel = entry.Model
					r.VerifiedNative = entry.Native
					r.Reason = nil
				case "unavailable":
					if !newEvidence {
						r.Validated = ""
						r.State = "unavailable"
						r.Constraints = result.Constraints
						r.CheckedAt = time.Now().UnixMilli()
						r.Reason = result.Reason
					}
				default:
					r.Reason = result.Reason
				}
				m.persistLocked()
			}()
		}
		workers.Wait()
	}()
	return nil
}
