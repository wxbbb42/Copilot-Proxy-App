package models

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"regexp"
	"strings"

	"github.com/wxbbb42/Copilot-Proxy-App/internal/protocol/jsonx"
)

func Digest(v any) string {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(v)
	hash := sha256.Sum256(bytes.TrimSuffix(b.Bytes(), []byte{'\n'}))
	return hex.EncodeToString(hash[:])
}

var versionPattern = regexp.MustCompile(`\d+`)
var gptVersionPattern = regexp.MustCompile(`(?i)^gpt-(\d+)(?:[.-](\d+))?(?:[.-](\d+))?`)
var oVersionPattern = regexp.MustCompile(`(?i)^o(\d+)(?:[.-](\d+))?`)

func ModelVersion(id string) []int {
	if parts := gptVersionPattern.FindStringSubmatch(id); parts != nil {
		return []int{3, int(jsonx.Number(parts[1])), int(jsonx.Number(parts[2])), int(jsonx.Number(parts[3]))}
	}
	if parts := oVersionPattern.FindStringSubmatch(id); parts != nil {
		return []int{2, int(jsonx.Number(parts[1])), int(jsonx.Number(parts[2])), 0}
	}
	v := []int{1, 0, 0, 0}
	for i, n := range versionPattern.FindAllString(id, 3) {
		v[i+1] = int(jsonx.Number(n))
	}
	return v
}
func variantRank(id string) int {
	for i, word := range []string{"astra", "sol", "terra", "luna", "codex"} {
		if strings.Contains(strings.ToLower(id), word) {
			return 80 - i*10
		}
	}
	if strings.Contains(strings.ToLower(id), "mini") {
		return 10
	}
	return 30
}
func Less(a, b string) bool {
	x, y := ModelVersion(a), ModelVersion(b)
	for i := range x {
		if x[i] != y[i] {
			return x[i] > y[i]
		}
	}
	if variantRank(a) != variantRank(b) {
		return variantRank(a) > variantRank(b)
	}
	return a < b
}
func Efforts(model object) []string {
	given := jsonx.StringsOf(jsonx.Nested(model, "capabilities", "supports", "reasoning_effort"))
	out := []string{}
	for _, value := range ProtocolValues["reasoning.effort"] {
		for _, g := range given {
			if strings.EqualFold(value, g) {
				out = append(out, value)
				break
			}
		}
	}
	return out
}

var InternalModel = regexp.MustCompile(`(?i)\binternal(?:\s+only)?\b`)

func AdvertisedEfforts(model object) any {
	if v := jsonx.Nested(model, "capabilities", "supports", "reasoning_effort"); v != nil {
		return v
	}
	return jsonx.Nested(model, "capabilities", "reasoning_effort")
}

// Copilot can advertise the total context window and the maximum prompt
// separately. Callers choose which limit they need; missing, fractional or
// malformed values don't mask a valid fallback.
func TokenLimit(model object, allowNumericString bool, fields ...string) int {
	limits := jsonx.Object(jsonx.Nested(model, "capabilities", "limits"))
	for _, field := range fields {
		if _, quoted := limits[field].(string); quoted && !allowNumericString {
			continue
		}
		n := jsonx.Number(limits[field])
		if n > 0 && n <= (1<<53)-1 && n == math.Trunc(n) {
			return int(n)
		}
	}
	return 0
}

// The Desktop list uses descending ID order inside its preference groups.
// Compare number runs numerically without importing Codex's family ranking.
func NaturalDescending(left, right string) bool {
	a, b := strings.ToLower(left), strings.ToLower(right)
	for len(a) > 0 && len(b) > 0 {
		if a[0] >= '0' && a[0] <= '9' && b[0] >= '0' && b[0] <= '9' {
			i, j := 0, 0
			for i < len(a) && a[i] >= '0' && a[i] <= '9' {
				i++
			}
			for j < len(b) && b[j] >= '0' && b[j] <= '9' {
				j++
			}
			x, y := strings.TrimLeft(a[:i], "0"), strings.TrimLeft(b[:j], "0")
			if len(x) != len(y) {
				return len(x) > len(y)
			}
			if x != y {
				return x > y
			}
			a, b = a[i:], b[j:]
			continue
		}
		if a[0] != b[0] {
			return a[0] > b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) > len(b)
}

var ValidID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// Fast endpoints are independently discovered and verified. A base model may
// use its sibling only when the sibling preserves every advertised capacity.
func FastBaseID(id string) string {
	if strings.HasSuffix(id, "-fast") && !strings.HasSuffix(id, "-fast-fast") {
		return strings.TrimSuffix(id, "-fast")
	}
	return ""
}

var ProtocolValues = map[string][]string{
	"reasoning.context": {"auto", "current_turn", "all_turns"},
	"reasoning.effort":  {"none", "minimal", "low", "medium", "high", "xhigh", "max"},
	"reasoning.summary": {"none", "auto", "concise", "detailed"},
	"text.verbosity":    {"low", "medium", "high"},
}

type object = map[string]any
