package bridge

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/wxbbb42/Copilot-Proxy-App/internal/protocol/jsonx"
)

type object = map[string]any

func readObject(r io.Reader, limit int64) (object, error) {
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("JSON body exceeds %d bytes", limit)
	}
	return decodeObject(b)
}

func decodeObject(b []byte) (object, error) {
	var v object
	decoder := json.NewDecoder(bytes.NewReader(b))
	decoder.UseNumber()
	if err := decoder.Decode(&v); err != nil {
		return nil, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, errors.New("unexpected data after JSON object")
	}
	if v == nil {
		return nil, errors.New("expected a JSON object")
	}
	return v, nil
}

func obj(v any) object                   { return jsonx.Object(v) }
func arr(v any) []any                    { return jsonx.Array(v) }
func str(v any) string                   { return jsonx.String(v) }
func number(v any) float64               { return jsonx.Number(v) }
func nested(v any, keys ...string) any   { return jsonx.Nested(v, keys...) }
func contains(v []string, s string) bool { return jsonx.Contains(v, s) }
func stringsOf(v any) []string           { return jsonx.StringsOf(v) }
func clone(v object) object              { return jsonx.Clone(v) }
func jsonBytes(v any) []byte             { return jsonx.Bytes(v) }
