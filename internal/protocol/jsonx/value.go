package jsonx

import (
	"encoding/json"
	"strconv"
	"strings"
)

func Object(v any) object {
	m, _ := v.(map[string]any)
	return m
}
func Array(v any) []any {
	switch a := v.(type) {
	case []any:
		return a
	case []object:
		out := make([]any, len(a))
		for i, x := range a {
			out[i] = x
		}
		return out
	case []string:
		out := make([]any, len(a))
		for i, x := range a {
			out[i] = x
		}
		return out
	default:
		return nil
	}
}
func String(v any) string {
	s, _ := v.(string)
	return s
}
func Number(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case int64:
		return float64(n)
	case json.Number:
		f, _ := n.Float64()
		return f
	case string:
		f, _ := strconv.ParseFloat(n, 64)
		return f
	}
	return 0
}
func Nested(v any, keys ...string) any {
	for _, k := range keys {
		v = Object(v)[k]
	}
	return v
}
func Contains(a []string, s string) bool {
	for _, v := range a {
		if s == v {
			return true
		}
	}
	return false
}
func StringsOf(v any) []string {
	if values, ok := v.([]string); ok {
		return append([]string{}, values...)
	}
	out := []string{}
	for _, x := range Array(v) {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}
func Clone(v object) object {
	b, _ := json.Marshal(v)
	var m object
	decoder := json.NewDecoder(strings.NewReader(string(b)))
	decoder.UseNumber()
	_ = decoder.Decode(&m)
	return m
}
func Bytes(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

type object = map[string]any
