package antigravity

import (
	"fmt"
	"github.com/wxbbb42/Copilot-Proxy-App/internal/protocol/jsonx"
	"strings"
)

// AddCloudModels augments an authenticated client's existing picker. The 32
// custom slots are shared with other providers. Never replace native entries,
// experiment flags, quota information or a user's default selection.
func AddCloudModels(doc object, models []Model) int {
	picker := jsonx.Object(doc["models"])
	if picker == nil {
		return 0
	}
	used := map[string]bool{}
	for _, v := range picker {
		used[jsonx.String(jsonx.Object(v)["model"])] = true
	}
	next := 334
	ids := []any{}
	for _, m := range models {
		key := "bifrost/" + strings.ReplaceAll(m.ID, "@", "-")
		if _, exists := picker[key]; exists {
			continue
		}
		for next <= 365 && used[fmt.Sprintf("MODEL_PLACEHOLDER_M%d", next)] {
			next++
		}
		if next > 365 {
			break
		}
		vision := jsonx.Nested(m.Model, "capabilities", "supports", "vision") == true
		mime := object{"text/plain": true}
		if vision {
			for _, ext := range []string{"jpeg", "png", "gif", "webp"} {
				mime["image/"+ext] = true
			}
		}
		row := object{
			"model":       fmt.Sprintf("MODEL_PLACEHOLDER_M%d", next),
			"displayName": m.Name + " · Copilot", "modelUrl": "gemini-api://" + m.ID,
			"maxTokens": m.Context, "maxOutputTokens": m.Output,
			"supportsThinking": m.Effort != "", "supportsThoughtCirculation": m.Effort != "",
			"supportsImages": vision, "supportedMimeTypes": mime,
			"apiProvider": "API_PROVIDER_GOOGLE_GEMINI", "modelProvider": "MODEL_PROVIDER_GOOGLE",
			"toolFormatterType": "TOOL_FORMATTER_TYPE_NONE",
		}
		if level := map[string]int{"low": 1, "medium": 2, "high": 3, "xhigh": 4, "max": 4}[m.Effort]; level > 0 {
			row["thinkingLevel"] = level
		}
		picker[key] = row
		ids = append(ids, key)
		next++
	}
	if len(ids) == 0 {
		return 0
	}
	sorts := jsonx.Array(doc["agentModelSorts"])
	var target object
	for _, v := range sorts {
		if row := jsonx.Object(v); row != nil && (target == nil || strings.EqualFold(jsonx.String(row["displayName"]), "recommended")) {
			target = row
		}
	}
	if target == nil {
		target = object{"displayName": "Recommended"}
		doc["agentModelSorts"] = append(sorts, target)
	}
	target["groups"] = append(jsonx.Array(target["groups"]), object{"displayName": "Bifröst · Copilot", "modelIds": ids})
	return len(ids)
}
