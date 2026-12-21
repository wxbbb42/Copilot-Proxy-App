package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/wxbbb42/Copilot-Proxy-App/internal/copilot"
)

func (a *App) discover(ctx context.Context, force bool) ([]object, error) {
	return a.discoverCatalog(ctx, force, true)
}

// Image and external gateways must not authorize a request from expired
// metadata when refreshing the account's current permissions failed.
func (a *App) discoverStrict(ctx context.Context, force bool) ([]object, error) {
	if snapshot, ok := ctx.Value(refreshCatalogKey{}).([]object); ok && !force {
		return snapshot, nil
	}
	return a.discoverCatalog(ctx, force, false)
}
func (a *App) discoverCatalog(ctx context.Context, force, allowStale bool) ([]object, error) {
	a.discoveryMu.Lock()
	defer a.discoveryMu.Unlock()
	a.mu.RLock()
	previous, at, gen := a.rawModels, a.rawAt, a.accountGeneration
	a.mu.RUnlock()
	if !force && previous != nil && time.Since(at) < time.Minute {
		return previous, nil
	}
	bounded, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	response, err := a.copilot(bounded, "GET", "/models", nil)
	var models []object
	if err == nil {
		data, e := copilot.ReadResponse(response, 4<<20)
		err = e
		if err == nil && response.StatusCode != 200 {
			err = fmt.Errorf("Copilot model list returned %d", response.StatusCode)
		}
		if err == nil {
			var raw struct {
				Data []object `json:"data"`
			}
			err = json.Unmarshal(data, &raw)
			if err == nil && raw.Data == nil {
				err = errors.New("Copilot model list has no data array")
			}
			if err == nil && force && !allowStale && len(raw.Data) == 0 {
				err = errors.New("Copilot returned an empty model list")
			}
			models = raw.Data
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if gen != a.accountGeneration {
		return nil, errors.New("account changed during model discovery")
	}
	if err != nil {
		if previous != nil && allowStale {
			log.Printf("Model refresh failed, retaining account snapshot: %v", err)
			return previous, nil
		}
		return nil, err
	}
	a.rawModels = models
	a.rawAt = time.Now()
	return models, nil
}
func (a *App) copilot(ctx context.Context, method, path string, body []byte) (*http.Response, error) {
	retried := false
	return a.copilotWithRetry(ctx, method, path, body, &retried)
}
func (a *App) copilotWithRetry(ctx context.Context, method, path string, body []byte, retried *bool) (*http.Response, error) {
	for {
		token, err := a.ensureToken(ctx)
		if err != nil {
			return nil, err
		}
		h := copilot.Headers(token)
		if len(body) > 0 {
			var flags struct{ Stream bool }
			if json.Unmarshal(body, &flags) == nil && flags.Stream {
				h.Set("Accept", "text/event-stream")
			}
		}
		response, err := a.request(ctx, method, "https://api.githubcopilot.com"+path, body, h)
		if err != nil {
			return nil, err
		}
		if response.StatusCode != 401 && response.StatusCode != 400 {
			return response, nil
		}
		data, err := copilot.ReadResponse(response, 16<<20)
		if err != nil {
			return nil, err
		}
		if authFailure(response.StatusCode, data) {
			a.invalidateToken(token)
			if !*retried {
				*retried = true
				continue
			}
		}
		response.Body = io.NopCloser(bytes.NewReader(data))
		return response, nil
	}
}

const probeTool = "bifrost_capability_check"
