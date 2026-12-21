package bridge

import "sync"

// Admission starts before decoding. This includes requests still preparing
// their first upstream call, which are not yet visible to the usage meter.
type admission struct {
	holdTarget string
	mu         sync.Mutex
	pending    map[string]int
	draining   bool
}

func (g *admission) enter(id string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.draining || g.holdTarget == "total" || g.holdTarget == id {
		return false
	}
	if g.pending == nil {
		g.pending = make(map[string]int)
	}
	g.pending[id]++
	return true
}
func (g *admission) leave(id string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.pending[id]--
	if g.pending[id] == 0 {
		delete(g.pending, id)
	}
}
func (g *admission) snapshot() map[string]int {
	g.mu.Lock()
	defer g.mu.Unlock()
	result := map[string]int{"total": 0}
	for k, v := range g.pending {
		result[k] = v
		result["total"] += v
	}
	return result
}

// PrepareQuit atomically closes admission only when idle or after the user
// chooses to wait. The control listener remains reachable during a drain.
func (a *App) PrepareQuit(wait bool) int {
	g := &a.admission
	g.mu.Lock()
	defer g.mu.Unlock()
	n := 0
	for _, v := range g.pending {
		n += v
	}
	if wait || n == 0 {
		g.draining = true
	}
	return n
}
func (a *App) CancelQuit() {
	a.admission.mu.Lock()
	defer a.admission.mu.Unlock()
	a.admission.draining = false
}

// The UI snapshot can be two seconds old. Recheck at the action boundary and
// prevent new calls from entering the affected bridge until the action returns.
// The caller serializes mutations with App.actions.
func (g *admission) hold(target string, confirmed int) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := 0
	for id, v := range g.pending {
		if target == "total" || target == id {
			n += v
		}
	}
	if n > confirmed {
		return false
	}
	g.holdTarget = target
	return true
}
func (g *admission) release() { g.mu.Lock(); g.holdTarget = ""; g.mu.Unlock() }
