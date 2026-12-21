package bridge

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
)

func (a *App) chatHistory() (*workbuddyChatHistory, workbuddyChatScope) {
	a.mu.Lock()
	defer a.mu.Unlock()
	scope := workbuddyChatScope{generation: a.accountGeneration, epoch: a.workbuddyCtx.Done()}
	if a.workbuddyHistory == nil || a.workbuddyHistory.scope != scope {
		a.workbuddyHistory = &workbuddyChatHistory{scope: scope, calls: map[string]workbuddyCachedCall{}}
	}
	return a.workbuddyHistory, scope
}

func (h *workbuddyChatHistory) lookup(scope workbuddyChatScope, callID string) (workbuddyCachedCall, bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.scope != scope || callID == "" {
		return workbuddyCachedCall{}, false, nil
	}
	call, ok := h.calls[callID]
	if ok && call.Ambiguous {
		return workbuddyCachedCall{}, false, fmt.Errorf("WorkBuddy tool call %q is ambiguous in this bridge session", callID)
	}
	return call, ok, nil
}

func (h *workbuddyChatHistory) record(scope workbuddyChatScope, callID string, call workbuddyCachedCall) {
	size := len(callID) + len(call.Name) + len(call.Arguments) + len(call.Signature) + len(call.Opaque)
	if callID == "" || size > workbuddyChatHistoryValueLimit {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.scope != scope {
		return
	}
	if previous, ok := h.calls[callID]; ok {
		if previous.Name != call.Name || previous.Arguments != call.Arguments || previous.Signature != call.Signature || previous.Opaque != call.Opaque {
			previous.Ambiguous = true
			h.calls[callID] = previous
		}
		return
	}
	h.calls[callID] = call
	h.order = append(h.order, callID)
	h.bytes += size
	for len(h.order) > workbuddyChatHistoryLimit || h.bytes > workbuddyChatHistoryBytesLimit {
		oldID := h.order[0]
		old := h.calls[oldID]
		h.bytes -= len(oldID) + len(old.Name) + len(old.Arguments) + len(old.Signature) + len(old.Opaque)
		delete(h.calls, oldID)
		h.order = h.order[1:]
	}
}

func encodeWorkBuddyChatEnvelope(model, opaque string, signatures map[string]string) string {
	if opaque == "" && len(signatures) == 0 {
		return ""
	}
	payload := workbuddyChatEnvelope{Version: workbuddyChatEnvelopeVersion, Model: model, Opaque: opaque, Signatures: signatures}
	return base64.StdEncoding.EncodeToString(jsonBytes(payload))
}

func decodeWorkBuddyChatEnvelope(value, model string) (workbuddyChatEnvelope, bool) {
	if len(value) > workbuddyChatHistoryValueLimit*2 {
		return workbuddyChatEnvelope{}, false
	}
	data, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		return workbuddyChatEnvelope{}, false
	}
	var payload workbuddyChatEnvelope
	if json.Unmarshal(data, &payload) != nil || payload.Version != workbuddyChatEnvelopeVersion || payload.Model != model {
		return workbuddyChatEnvelope{}, false
	}
	return payload, true
}
