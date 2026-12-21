// Package activity measures desktop inference requests without retaining conversations.
package activity

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/wxbbb42/Copilot-Proxy-App/internal/config"
	"github.com/wxbbb42/Copilot-Proxy-App/internal/providers"
)

type totals struct {
	Requests, Failed, Cancelled, Incomplete, FirstMS, Samples, Input, Output, Cached, Reports, Saved int64
	Clients, Models                                                                                  map[string]int64
}

func empty() *totals { return &totals{Clients: map[string]int64{}, Models: map[string]int64{}} }

type Meter struct {
	flushMu        sync.Mutex
	mu             sync.Mutex
	path           string
	days           map[string]*totals
	active         map[*request]bool
	recent         map[string]notice
	dirty, unsaved bool
}
type notice struct {
	label string
	until time.Time
}
type request struct {
	meter                                              *Meter
	client, model, phase                               string
	start, last, first                                 time.Time
	attempts, status                                   int
	failed, stream, terminal, incomplete, chatFinished bool
	saved                                              int64
	tokens                                             usage
}
type requestKey struct{}

func current(ctx context.Context) *request { r, _ := ctx.Value(requestKey{}).(*request); return r }

func New(path string) *Meter {
	m := &Meter{path: path, days: map[string]*totals{}, active: map[*request]bool{}, recent: map[string]notice{}}
	if path != "" {
		data, err := os.ReadFile(path)
		if err == nil {
			var days map[string]*totals
			if json.Unmarshal(data, &days) == nil && days != nil {
				for k, d := range days {
					if d != nil && d.Clients != nil && d.Models != nil {
						m.days[k] = d
					}
				}
			} else {
				m.unsaved = true
				m.path = ""
			}
		} else if !os.IsNotExist(err) {
			m.unsaved = true
			m.path = ""
		}
	}
	m.prune(time.Now())
	if path == "" {
		m.unsaved = true
	}
	return m
}
func (m *Meter) prune(now time.Time) {
	cutoff := now.AddDate(0, 0, -6).Format(time.DateOnly)
	for k := range m.days {
		if k < cutoff || k > now.Format(time.DateOnly) {
			delete(m.days, k)
			m.dirty = true
		}
	}
}

// Keep filesystem latency off the live stream's mutex. A request finishing
// during the write marks the next snapshot dirty independently.
func (m *Meter) Flush() {
	if m == nil || m.path == "" {
		return
	}
	m.flushMu.Lock()
	defer m.flushMu.Unlock()
	m.mu.Lock()
	m.prune(time.Now())
	if !m.dirty {
		m.mu.Unlock()
		return
	}
	data, err := json.Marshal(m.days)
	m.dirty = false
	m.mu.Unlock()
	if err == nil {
		err = config.WriteAtomic(m.path, append(data, '\n'))
	}
	m.mu.Lock()
	m.unsaved = err != nil
	m.dirty = m.dirty || m.unsaved
	m.mu.Unlock()
}

func (m *Meter) Track(client string, w http.ResponseWriter, r *http.Request, handler http.HandlerFunc) {
	if m == nil || r.Method != "POST" {
		handler(w, r)
		return
	}
	q := &request{meter: m, client: client, start: time.Now()}
	writer := &statusWriter{ResponseWriter: w}
	returned := false
	defer func() {
		// A gateway can abort after sending HTTP 200 (e.g. invalid tool stream).
		if !returned {
			writer.code = 502
		}
		q.finish(writer.code, r.Context().Err() != nil)
	}()
	handler(writer, r.WithContext(context.WithValue(r.Context(), requestKey{}, q)))
	returned = true
}

type statusWriter struct {
	http.ResponseWriter
	code int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.code == 0 {
		w.code = code
	}
	w.ResponseWriter.WriteHeader(code)
}
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *statusWriter) Flush()                      { _ = http.NewResponseController(w.ResponseWriter).Flush() }
func (w *statusWriter) Write(b []byte) (int, error) {
	n, err := w.ResponseWriter.Write(b)
	if err != nil {
		w.code = 502
	}
	return n, err
}

var modelID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_./-]{0,95}$`)

// Model accepts a catalog ID resolved by the bridge, never a raw prompt or URL.
func Model(ctx context.Context, id string) {
	if r := current(ctx); r != nil && modelID.MatchString(id) {
		r.meter.mu.Lock()
		defer r.meter.mu.Unlock()
		if r.model == "" {
			r.model = id
		}
	}
}
func Saved(ctx context.Context, n int) {
	if r := current(ctx); r != nil && n > 0 {
		r.meter.mu.Lock()
		r.saved += int64(n)
		r.meter.mu.Unlock()
	}
}
func Sending(ctx context.Context) {
	if r := current(ctx); r != nil {
		m := r.meter
		m.mu.Lock()
		defer m.mu.Unlock()
		m.active[r] = true
		r.stream, r.terminal, r.incomplete, r.chatFinished = false, false, false, false
		r.attempts++
		r.status = 0
		r.last = time.Now()
		r.phase = "Sending"
		if r.attempts > 1 {
			r.phase = "Retrying"
		}
	}
}
func Waiting(ctx context.Context) {
	if r := current(ctx); r != nil {
		r.meter.mu.Lock()
		defer r.meter.mu.Unlock()
		r.last = time.Now()
		if r.attempts == 1 && r.phase == "Sending" {
			r.phase = "Waiting"
		}
	}
}
func (r *request) finish(code int, cancelled bool) {
	m := r.meter
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.active[r] {
		return
	}
	delete(m.active, r)
	now := time.Now()
	date := now.Format(time.DateOnly)
	if m.days[date] == nil {
		m.days[date] = empty()
	}
	d := m.days[date]
	m.dirty = true
	d.Requests++
	d.Clients[r.client]++
	if r.model != "" && (len(d.Models) < 128 || d.Models[r.model] > 0) {
		d.Models[r.model]++
	}
	if cancelled {
		d.Cancelled++
	} else if code >= 400 || r.status >= 400 || r.failed {
		d.Failed++
		label := "Failed"
		if code == 429 || r.status == 429 {
			label = "Rate limited"
		}
		m.recent[r.client] = notice{label, now.Add(12 * time.Second)}
	} else if r.incomplete || r.stream && !r.terminal {
		d.Incomplete++
		m.recent[r.client] = notice{"Incomplete", now.Add(12 * time.Second)}
	}
	if !r.first.IsZero() {
		d.FirstMS += r.first.Sub(r.start).Milliseconds()
		d.Samples++
	}
	if r.tokens.reported {
		d.Reports++
		d.Input += r.tokens.input
		d.Output += r.tokens.output
		d.Cached += r.tokens.cached
	}
	d.Saved += r.saved
}

type Snapshot struct {
	Labels      map[string]string `json:"labels"`
	Current     map[string]string `json:"models"`
	Count       int               `json:"count"`
	Today, Week Report
	Running     map[string]int `json:"running"`
	Details     []string       `json:"details"`
	Storage     string         `json:"storage"`
	Unsaved     bool           `json:"unsaved"`
}
type Report struct {
	Requests, Failed, Cancelled, Incomplete, Reports int64
	Success, Summary                                 string
	First, Tokens, Saved                             string
	Clients                                          map[string]int64
	Models                                           []string
}

func (m *Meter) Snapshot(now time.Time) Snapshot {
	if m == nil {
		return Snapshot{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s := Snapshot{Running: map[string]int{}, Labels: map[string]string{}, Current: map[string]string{}, Count: len(m.active), Unsaved: m.unsaved}
	if m.unsaved {
		s.Storage = "Save failed · retrying"
		if m.path == "" {
			s.Storage = "Session only · history unavailable"
		}
	}
	for _, p := range providers.All() {
		label := "Idle"
		recent := m.recent[p.ID]
		problem := ""
		if now.Before(recent.until) {
			problem = recent.label
		}
		var details []string
		stalled := 0
		for r := range m.active {
			if r.client != p.ID {
				continue
			}
			phase := r.phase
			if now.Sub(r.last) >= 45*time.Second {
				phase = "Stalled"
				stalled++
			}
			label = fmt.Sprintf("%s · %ds", phase, max(0, int(now.Sub(r.start).Seconds())))
			s.Current[p.ID] = r.model
			details = append(details, strings.Join(strings.Fields(p.Name+" "+r.model+" · "+label), " "))
		}
		n := len(details)
		s.Running[p.ID] = n
		if n > 1 {
			delete(s.Current, p.ID)
			label = fmt.Sprintf("%d running", n)
			if stalled > 0 {
				label += fmt.Sprintf(" · %d stalled", stalled)
			}
		}
		sort.Strings(details)
		if problem != "" {
			details = append(details, p.Name+" · "+problem+" (recent)")
			if n == 0 {
				label = problem
			} else {
				label = fmt.Sprintf("%d live · %s", n, problem)
			}
		}
		s.Details = append(s.Details, details...)
		s.Labels[p.ID] = label
	}
	s.Today = m.report(now, 1)
	s.Week = m.report(now, 7)
	return s
}
func (m *Meter) report(now time.Time, n int) Report {
	sum := empty()
	for i := 0; i < n; i++ {
		d := m.days[now.AddDate(0, 0, -i).Format(time.DateOnly)]
		if d == nil {
			continue
		}
		sum.Requests += d.Requests
		sum.Failed += d.Failed
		sum.Cancelled += d.Cancelled
		sum.Incomplete += d.Incomplete
		sum.Input += d.Input
		sum.Output += d.Output
		sum.Cached += d.Cached
		sum.Reports += d.Reports
		sum.FirstMS += d.FirstMS
		sum.Samples += d.Samples
		sum.Saved += d.Saved
		for k, v := range d.Clients {
			sum.Clients[k] += v
		}
		for k, v := range d.Models {
			sum.Models[k] += v
		}
	}
	r := Report{Requests: sum.Requests, Incomplete: sum.Incomplete, Reports: sum.Reports, Success: "—", Failed: sum.Failed, Cancelled: sum.Cancelled, Clients: sum.Clients, First: "—", Tokens: "No token data reported", Saved: fmt.Sprintf("%.1f MiB", float64(sum.Saved)/(1<<20))}
	if sum.Samples > 0 {
		r.First = fmt.Sprintf("%.2fs", float64(sum.FirstMS)/float64(sum.Samples)/1000)
	}
	if sum.Reports > 0 {
		r.Tokens = fmt.Sprintf("%s in · %s out · %s cached", units(sum.Input), units(sum.Output), units(sum.Cached))
	}
	var names []string
	for name := range sum.Models {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		if sum.Models[names[i]] == sum.Models[names[j]] {
			return names[i] < names[j]
		}
		return sum.Models[names[i]] > sum.Models[names[j]]
	})
	for _, name := range names[:min(3, len(names))] {
		r.Models = append(r.Models, fmt.Sprintf("%s   ·   %d", name, sum.Models[name]))
	}
	if r.Requests > 0 {
		completed := r.Requests - r.Cancelled - r.Failed - r.Incomplete
		r.Success = fmt.Sprintf("%d%%", 100*completed/r.Requests)
	}
	lines := []string{fmt.Sprintf("%d requests · %s success · %s first byte", r.Requests, r.Success, r.First),
		fmt.Sprintf("%d failed · %d incomplete · %d canceled", r.Failed, r.Incomplete, r.Cancelled)}
	for _, p := range providers.All() {
		lines = append(lines, fmt.Sprintf("%s   %d", p.Name, r.Clients[p.ID]))
	}
	lines = append(lines, fmt.Sprintf("Tokens reported for %d/%d requests", r.Reports, r.Requests), r.Tokens, "Codex upload saved: "+r.Saved)
	if len(r.Models) > 0 {
		lines = append(lines, "Top models")
		lines = append(lines, r.Models...)
	}
	lines = append(lines, "Success counts completed requests out of all requests. Local totals are not billing data.")
	r.Summary = strings.Join(lines, "\n")
	return r
}
func units(n int64) string {
	if n >= 1000000 {
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	}
	if n >= 10000 {
		return fmt.Sprintf("%.1fk", float64(n)/1e3)
	}
	return fmt.Sprint(n)
}
