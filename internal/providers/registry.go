// Package providers defines the ordered desktop contract shared with Cocoa.
package providers

import (
	"encoding/json"
	"slices"

	"github.com/wxbbb42/Copilot-Proxy-App/assets"
)

type Provider struct{ ID, Name, Menu, Support string }

func (p Provider) Enabled() string { return p.ID + "Enabled" }
func (p Provider) Open() string    { return "/api/" + p.ID + "/open" }
func (p Provider) Toggle() string  { return "/api/toggle-" + p.ID }

var ordered []Provider

func init() {
	if err := json.Unmarshal(assets.ProviderManifest, &ordered); err != nil {
		panic(err)
	}
}
func All() []Provider { return slices.Clone(ordered) }
func ForAction(path string) (Provider, bool) {
	for _, p := range ordered {
		if path == p.Open() || path == p.Toggle() {
			return p, true
		}
	}
	return Provider{}, false
}
