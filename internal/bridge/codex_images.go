package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"
)

const (
	codexResponsesOutboundMaxBytes = 28 << 20
	// Leave two slots below the upstream limit of 50 images per request.
	codexResponsesOutboundMaxImages = 48
	codexImageOmissionText          = "[Image omitted for request size. Do not infer its contents. Ask the user to reattach it only if needed.]"
)

var errCodexResponsesRequestTooLarge = errors.New("Codex Responses request exceeds the Copilot payload limit")

type codexImageLimits struct {
	MaxBytes  int
	MaxImages int
}

type codexImageCompaction struct {
	InputBytes       int
	OutputBytes      int
	ImagesBefore     int
	ImagesKept       int
	ImagesOmitted    int
	ImagesCompressed int
	CountLimited     bool
	SizeLimited      bool
}

type codexImageSlot struct {
	parts      []any
	index      int
	generated  object
	savedBytes int
	original   string
	current    bool
}

func codexImageOmissionPart() object {
	return object{"type": "input_text", "text": codexImageOmissionText}
}

func (s codexImageSlot) omit() {
	if s.parts != nil {
		s.parts[s.index] = codexImageOmissionPart()
		return
	}
	s.generated["result"] = ""
}

func codexStructuredParts(parent object, field string) []any {
	value, ok := parent[field]
	if !ok {
		return nil
	}
	parts := arr(value)
	if parts == nil {
		return nil
	}
	// JSON decoding always produces []any. Keeping this normalization makes the
	// helper safe for synthetic callers without changing the wire shape.
	if _, ok := value.([]any); !ok {
		parent[field] = parts
	}
	return parts
}

func codexInputImage(part object) bool {
	if str(part["type"]) != "input_image" {
		return false
	}
	if _, ok := part["image_url"].(string); ok {
		return true
	}
	_, ok := part["file_id"].(string)
	return ok
}

func appendCodexContentImages(slots []codexImageSlot, parts []any, markerBytes int) ([]codexImageSlot, error) {
	for index, raw := range parts {
		part := obj(raw)
		if !codexInputImage(part) {
			continue
		}
		// Normal data URLs consist of ASCII with no JSON escapes. Avoid a
		// second full-size allocation while measuring each attachment.
		url := str(part["image_url"])
		ref := part
		extra := 0
		if payload, _ := inlinePayload(url); payload != "" && !strings.ContainsAny(payload, "\r\n\t\\\"<>&") {
			ref = maps.Clone(part)
			ref["image_url"] = ""
			extra = len(url)
		}
		encoded, err := json.Marshal(ref)
		if err != nil {
			return nil, err
		}
		slots = append(slots, codexImageSlot{parts: parts, index: index, original: url, savedBytes: len(encoded) + extra - markerBytes})
	}
	return slots, nil
}

func collectCodexResponseImages(body object) ([]codexImageSlot, error) {
	marker, err := json.Marshal(codexImageOmissionPart())
	if err != nil {
		return nil, err
	}
	slots := []codexImageSlot{}
	input := arr(body["input"])
	latestUser := -1
	for i, raw := range input {
		item := obj(raw)
		if item["role"] == "user" && (item["type"] == nil || item["type"] == "message") {
			latestUser = i
		}
	}
	for i, raw := range input {
		start := len(slots)
		item := obj(raw)
		typ := str(item["type"])
		isMessage := typ == "message"
		if typ == "" {
			role := str(item["role"])
			isMessage = contains([]string{"system", "developer", "user", "assistant"}, role)
		}
		if isMessage {
			slots, err = appendCodexContentImages(slots, codexStructuredParts(item, "content"), len(marker))
			if i == latestUser {
				for j := start; j < len(slots); j++ {
					slots[j].current = true
				}
			}
			if err != nil {
				return nil, err
			}
			continue
		}
		if typ == "function_call_output" || typ == "custom_tool_call_output" {
			slots, err = appendCodexContentImages(slots, codexStructuredParts(item, "output"), len(marker))
			if err != nil {
				return nil, err
			}
			continue
		}
		if typ == "image_generation_call" {
			result := str(item["result"])
			if result == "" {
				continue
			}
			encoded, marshalErr := json.Marshal(result)
			if marshalErr != nil {
				return nil, marshalErr
			}
			slots = append(slots, codexImageSlot{generated: item, savedBytes: len(encoded) - 2})
		}
	}
	return slots, nil
}

// compactCodexResponseImages mutates only the decoded request object supplied
// by the current HTTP call. A nil wire means the original request bytes remain
// valid and must be forwarded byte-for-byte.
func compactCodexResponseImages(body object, originalBytes int, limits codexImageLimits) ([]byte, codexImageCompaction, error) {
	return prepareImages(context.Background(), body, originalBytes, limits)
}

func (a *App) recordImageStats(epoch context.Context, stats codexImageCompaction) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if epoch != a.imageCtx || epoch.Err() != nil {
		return
	}
	a.imageSummary = fmt.Sprintf("Codex %.1f → %.1f MiB · %d/%d images", float64(stats.InputBytes)/(1<<20), float64(stats.OutputBytes)/(1<<20), stats.ImagesKept, stats.ImagesBefore)
}

func prepareImages(ctx context.Context, body object, originalBytes int, limits codexImageLimits) ([]byte, codexImageCompaction, error) {
	stats := codexImageCompaction{InputBytes: originalBytes, OutputBytes: originalBytes}
	if limits.MaxBytes <= 0 || limits.MaxImages < 0 {
		return nil, stats, errors.New("invalid Codex image compaction limits")
	}
	slots, err := collectCodexResponseImages(body)
	if err != nil {
		return nil, stats, err
	}
	// The last user attachment outranks later tool screenshots. Only reorder
	// slot references, never the original messages or the tool call sequence.
	for i := len(slots) - 1; i >= 0; i-- {
		if slots[i].current {
			last := slots[i]
			copy(slots[i:], slots[i+1:])
			slots[len(slots)-1] = last
			break
		}
	}
	stats.ImagesBefore = len(slots)
	stats.ImagesKept = len(slots)
	stats.CountLimited = len(slots) > limits.MaxImages
	stats.SizeLimited = originalBytes > limits.MaxBytes
	soft := limits.MaxBytes * 24 / 28
	if !stats.CountLimited && originalBytes <= soft {
		return nil, stats, nil
	}
	if len(slots) == 0 {
		if stats.SizeLimited {
			return nil, stats, errCodexResponsesRequestTooLarge
		}
		return nil, stats, nil
	}
	work := imageWork{ctx: ctx, deadline: time.Now().Add(2500 * time.Millisecond), pixels: 96_000_000}
	projected := originalBytes
	target := limits.MaxBytes * 26 / 28
	if !stats.SizeLimited {
		target = limits.MaxBytes * 23 / 28
	}
	changed := false
	omitted := 0
	compressed := make([]bool, len(slots))
	omit := func(i int) {
		slot := slots[i]
		projected -= slot.savedBytes
		if compressed[i] {
			stats.ImagesCompressed--
		}
		slot.omit()
		omitted++
		changed = true
	}
	// A count limit cannot be addressed by recompression.
	for omitted < len(slots)-limits.MaxImages {
		omit(omitted)
	}
	shrink := func(i, stage int) {
		slot := &slots[i]
		if slot.original == "" {
			return
		}
		part := obj(slot.parts[slot.index])
		out := work.encode(slot.original, stage)
		if out == "" {
			return
		}
		old := str(part["image_url"])
		if len(out) >= len(old) {
			return
		}
		part["image_url"] = out
		saved := len(old) - len(out)
		projected -= saved
		slot.savedBytes -= saved
		if !compressed[i] {
			stats.ImagesCompressed++
			compressed[i] = true
		}
		changed = true
	}
	// Prefer full-resolution history. Keep the newest two originals below
	// the hard limit and avoid resizing anything unless still over budget.
	if originalBytes > soft {
		for i := omitted; i < len(slots)-1 && projected > target; i++ {
			if i == len(slots)-2 && projected <= limits.MaxBytes {
				break
			}
			shrink(i, 0)
		}
	}
	if projected > limits.MaxBytes {
		for stage := 1; stage <= 2 && projected > limits.MaxBytes; stage++ {
			for i := omitted; i < len(slots)-1 && projected > target; i++ {
				shrink(i, stage)
			}
		}
	}
	if !changed && !stats.SizeLimited {
		return nil, stats, nil
	}
	wire, err := json.Marshal(body)
	if err != nil {
		return nil, stats, err
	}
	projected = len(wire)
	if projected > limits.MaxBytes {
		stats.SizeLimited = true
		for omitted < len(slots)-1 && projected > limits.MaxBytes {
			omit(omitted)
		}
		if projected > limits.MaxBytes && omitted < len(slots) {
			last := len(slots) - 1
			for stage := 0; stage <= 2 && projected > limits.MaxBytes; stage++ {
				shrink(last, stage)
			}
			// A prior turn can be dropped. Do not silently discard the only
			// visual evidence for the user's latest instruction.
			if projected > limits.MaxBytes && !slots[last].current {
				omit(last)
			}
		}
		wire, err = json.Marshal(body)
		if err != nil {
			return nil, stats, err
		}
	}
	stats.OutputBytes = len(wire)
	stats.ImagesOmitted = omitted
	stats.ImagesKept = len(slots) - omitted
	if len(wire) > limits.MaxBytes {
		return nil, stats, errCodexResponsesRequestTooLarge
	}
	return wire, stats, nil
}

func codexResponsesRequestTooLargeBody() object {
	return object{"error": object{
		"type":    "invalid_request_error",
		"code":    "request_too_large",
		"param":   "input",
		"message": "The Codex request still exceeds 28 MiB. Reduce the latest image, attachments or tool output, or compact this conversation before retrying.",
	}}
}
