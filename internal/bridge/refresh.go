package bridge

import "time"

func (a *App) scheduleUsageRefresh() {
	a.mu.Lock()
	gen := a.accountGeneration
	if !a.stateReady || a.state.Token == "" || a.ctx.Err() != nil || time.Since(a.usageAt) < time.Minute || (a.usageRefreshing && a.usageRefreshGeneration == gen) {
		a.mu.Unlock()
		return
	}
	a.usageRefreshing = true
	a.usageRefreshGeneration = gen
	// Stop cancels under this same lock, before Wait, so no new worker can be
	// added after shutdown starts waiting for its existing workers.
	a.wg.Add(1)
	a.mu.Unlock()
	go func() {
		defer a.wg.Done()
		defer func() {
			a.mu.Lock()
			if a.usageRefreshGeneration == gen {
				a.usageRefreshing = false
			}
			a.mu.Unlock()
		}()
		a.refreshUsage()
	}()
}
