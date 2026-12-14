package claude

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	catalog "github.com/wxbbb42/Copilot-Proxy-App/internal/models"
	"github.com/wxbbb42/Copilot-Proxy-App/internal/protocol/jsonx"
)

const AliasPrefix = "claude-sonnet-kb-"
const LegacyAliasPrefix = "claude-sonnet-4-6-kb-"

type Route struct {
	ID, Name, Format, Path, BehavesAs, MaxEffort string
	Model                                        object
	Supports1M                                   bool
}

func CopilotTransport(model object) (string, string) {
	v, exists := model["supported_endpoints"]
	if !exists || v == nil {
		return "chat", "/chat/completions"
	}
	paths := jsonx.StringsOf(v)
	order := []string{"chat", "responses", "messages"}
	id, vendor := strings.ToLower(jsonx.String(model["id"])), strings.ToLower(jsonx.String(model["vendor"]))
	if vendor == "anthropic" || strings.HasPrefix(id, "claude-") {
		order = []string{"messages", "chat", "responses"}
	} else if vendor == "openai" || KnownOpenAIReasoning(id) || strings.HasPrefix(id, "gpt-") {
		order = []string{"responses", "chat", "messages"}
	}
	for _, format := range order {
		for _, candidate := range map[string][]string{"messages": {"/v1/messages"}, "responses": {"/responses", "/v1/responses"}, "chat": {"/chat/completions", "/v1/chat/completions"}}[format] {
			for _, path := range paths {
				if strings.TrimRight(strings.SplitN(path, "?", 2)[0], "/") == candidate {
					return format, candidate
				}
			}
		}
	}
	return "", ""
}

var ClaudeRoleID = regexp.MustCompile(`(?i)^claude-(?:sonnet|opus|haiku|fable)-[a-z0-9.-]+$`)
var openAIReasoningID = regexp.MustCompile(`(?i)^(?:gpt-(\d+)|o\d+(?:-|$))`)
var builtInClaudeRole = regexp.MustCompile(`^(?:claude-(?:\d+(?:-\d+)?-)?)?(sonnet|haiku|opus|fable)(?:plan)?(?:-\d+(?:[.\-]\d+)*(?:-1m)?)?$`)

func KnownOpenAIReasoning(id string) bool {
	m := openAIReasoningID.FindStringSubmatch(id)
	if m == nil {
		return false
	}
	if m[1] == "" {
		return true
	}
	n, _ := strconv.Atoi(m[1])
	return n >= 5
}
func ClaudePickerID(model object) string {
	id := jsonx.String(model["id"])
	if ClaudeRoleID.MatchString(id) {
		return decimalVersion.ReplaceAllString(id, "$1-$2")
	}
	h := sha256.Sum256([]byte(id))
	return fmt.Sprintf("%s%06d-%06d", AliasPrefix, binary.BigEndian.Uint32(h[:4])%1000000, binary.BigEndian.Uint32(h[4:8])%1000000)
}
func canonicalClaudeEffort(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	switch v {
	case "extra_high", "extra-high", "extra high":
		return "xhigh"
	}
	return v
}

var desktopEffortLevels = []string{"low", "medium", "high", "xhigh", "max"}
var wireEffortLevels = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}

func claudeEffortValues(value any) map[string]string {
	out := map[string]string{}
	for _, v := range jsonx.StringsOf(value) {
		wire := strings.TrimSpace(v)
		level := canonicalClaudeEffort(wire)
		standard := strings.ToLower(wire) == level
		if level != "" && (out[level] == "" || standard) {
			if standard {
				wire = level
			}
			out[level] = wire
		}
	}
	return out
}
func desktopEffortProfile(model object) (string, string) {
	value := catalog.AdvertisedEfforts(model)
	if jsonx.Array(value) == nil || strings.EqualFold(jsonx.String(model["vendor"]), "anthropic") || strings.HasPrefix(strings.TrimPrefix(strings.ToLower(jsonx.String(model["id"])), "anthropic/"), "claude-") {
		return "", ""
	}
	v := claudeEffortValues(value)
	if v["xhigh"] == "" && v["low"] != "" && v["medium"] != "" && v["high"] != "" && v["max"] != "" {
		return "claude-sonnet-4-6", "max"
	}
	n := 0
	for _, level := range desktopEffortLevels {
		if v[level] == "" {
			break
		}
		n++
	}
	if n == 0 {
		return "", ""
	}
	if n == 1 {
		for _, level := range desktopEffortLevels[1:] {
			if v[level] != "" {
				return "", ""
			}
		}
	}
	// This template matches a 200k window exactly. Its CLI clamps xhigh to
	// high, so it is only suitable when the model doesn't offer xhigh.
	if catalog.TokenLimit(model, true, "max_context_window_tokens") == 200000 &&
		v["xhigh"] == "" && !strings.HasSuffix(strings.ToLower(jsonx.String(model["id"])), "-1m") {
		return "claude-sonnet-4-6", desktopEffortLevels[n-1]
	}
	return "claude-sonnet-5", desktopEffortLevels[n-1]
}
func ChooseEffort(req, model object) string {
	advertised := catalog.AdvertisedEfforts(model)
	if advertised == false || (advertised == nil && !KnownOpenAIReasoning(jsonx.String(model["id"]))) {
		return ""
	}
	if jsonx.Array(advertised) == nil {
		advertised = []any{"low", "medium", "high"}
	}
	values := claudeEffortValues(advertised)
	wanted := jsonx.String(jsonx.Nested(req, "output_config", "effort"))
	thinking := jsonx.Object(req["thinking"])
	if thinking["type"] == "disabled" {
		wanted = "none"
	} else if wanted == "" && thinking["type"] == "adaptive" {
		wanted = "xhigh"
	} else if wanted == "" && thinking["type"] == "enabled" {
		wanted = "high"
		if value, provided := thinking["budget_tokens"]; provided {
			if budget := jsonx.Number(value); budget < 4000 {
				wanted = "low"
			} else if budget < 16000 {
				wanted = "medium"
			}
		}
	}
	wanted = canonicalClaudeEffort(wanted)
	if values[wanted] != "" {
		return values[wanted]
	}
	if wanted == "ultracode" {
		wanted = "xhigh"
	}
	target := -1
	for i, l := range wireEffortLevels {
		if l == wanted {
			target = i
		}
	}
	if target < 0 {
		return ""
	}
	selected := ""
	for i, l := range wireEffortLevels {
		if values[l] != "" {
			if selected == "" || i <= target {
				selected = values[l]
			}
		}
	}
	return selected
}
func BuildRoutes(raw []object) []Route {
	routes := []Route{}
	seen := map[string]bool{}
	for _, model := range raw {
		id := jsonx.String(model["id"])
		if strings.TrimSpace(id) == "" || seen[id] {
			continue
		}
		if jsonx.Nested(model, "capabilities", "type") != "chat" || jsonx.Nested(model, "capabilities", "supports", "tool_calls") != true || jsonx.Nested(model, "capabilities", "supports", "streaming") != true {
			continue
		}
		if model["model_picker_enabled"] == false {
			continue
		}
		if p := jsonx.String(jsonx.Nested(model, "policy", "state")); p != "" && p != "enabled" {
			continue
		}
		if catalog.InternalModel.MatchString(id + " " + jsonx.String(model["name"]) + " " + jsonx.String(model["description"])) {
			continue
		}
		format, path := CopilotTransport(model)
		if path == "" {
			continue
		}
		seen[id] = true
		name := jsonx.String(model["name"])
		if name == "" {
			name = id
		}
		behaves, maxEffort := desktopEffortProfile(model)
		limit := catalog.TokenLimit(model, true, "max_context_window_tokens", "max_prompt_tokens")
		routes = append(routes, Route{ID: ClaudePickerID(model), Name: name, Format: format, Path: path, Model: model, BehavesAs: behaves, MaxEffort: maxEffort, Supports1M: limit >= 1000000 || strings.HasSuffix(strings.ToLower(id), "-1m")})
	}
	rank := func(r Route) int {
		if r.Model["is_chat_default"] == true {
			return 0
		}
		if strings.HasPrefix(jsonx.String(r.Model["id"]), "claude-sonnet-") {
			return 1
		}
		if len(jsonx.Array(catalog.AdvertisedEfforts(r.Model))) > 0 {
			return 2
		}
		return 3
	}
	sort.SliceStable(routes, func(i, j int) bool {
		if rank(routes[i]) != rank(routes[j]) {
			return rank(routes[i]) < rank(routes[j])
		}
		return catalog.NaturalDescending(jsonx.String(routes[i].Model["id"]), jsonx.String(routes[j].Model["id"]))
	})
	return routes
}

func ResolveRoute(routes []Route, requested string) *Route {
	id := strings.ToLower(strings.TrimSpace(requested))
	id = strings.TrimPrefix(id, "anthropic/")
	if strings.HasPrefix(id, LegacyAliasPrefix) {
		id = AliasPrefix + strings.TrimPrefix(id, LegacyAliasPrefix)
	}
	base := strings.TrimSpace(strings.TrimSuffix(id, "[1m]"))
	matches := func(r Route, s string) bool {
		return strings.ToLower(r.ID) == s || strings.ToLower(jsonx.String(r.Model["id"])) == s
	}
	if id != base {
		for i, r := range routes {
			if matches(r, base+"-1m") {
				return &routes[i]
			}
		}
	}
	for i, r := range routes {
		if matches(r, base) {
			return &routes[i]
		}
	}
	if strings.HasPrefix(base, AliasPrefix) {
		return nil
	}
	if base == "default" && len(routes) > 0 {
		return &routes[0]
	}
	role := builtInClaudeRole.FindStringSubmatch(base)
	if role == nil {
		return nil
	}
	pattern := regexp.MustCompile(`^claude-(?:[\d.-]+-)?` + role[1] + `(?:-|$)`)
	for i, r := range routes {
		if pattern.MatchString(jsonx.String(r.Model["id"])) {
			return &routes[i]
		}
	}
	if len(routes) > 0 {
		return &routes[0]
	}
	return nil
}
func ListModels(routes []Route, desktop bool) object {
	data := []any{}
	var first, last any
	for i, r := range routes {
		if desktop && i >= 200 {
			break
		}
		id := r.ID
		if !desktop {
			if strings.HasPrefix(id, AliasPrefix) {
				id = LegacyAliasPrefix + strings.TrimPrefix(id, AliasPrefix)
			}
			if strings.HasSuffix(strings.ToLower(id), "-1m") {
				id = id[:len(id)-3] + "[1m]"
			}
		}
		m := object{"type": "model", "id": id, "display_name": r.Name, "description": "GitHub Copilot · " + jsonx.String(r.Model["id"]), "created_at": "2024-01-01T00:00:00Z"}
		if r.Supports1M {
			m["supports1m"] = true
		}
		if desktop {
			m["supports_1m"] = r.Supports1M
			if limit := catalog.TokenLimit(r.Model, true, "max_prompt_tokens"); limit > 0 {
				m["max_input_tokens"] = limit
			}
		}
		if first == nil {
			first = id
		}
		last = id
		data = append(data, m)
	}
	return object{"data": data, "has_more": false, "first_id": first, "last_id": last}
}

type object = map[string]any

var decimalVersion = regexp.MustCompile(`(\d+)\.(\d+)`)
