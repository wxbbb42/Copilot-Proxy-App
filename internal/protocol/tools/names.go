package tools

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"sort"
)

var ValidName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

type Names struct {
	OriginalToWire map[string]string
	WireToOriginal map[string]string
}

func NewNames(names []string) (Names, error) {
	sort.Strings(names)
	mapping := Names{OriginalToWire: map[string]string{}, WireToOriginal: map[string]string{}}
	for _, name := range names {
		if !ValidName.MatchString(name) {
			continue
		}
		if previous := mapping.WireToOriginal[name]; previous != "" && previous != name {
			return mapping, errors.New("Tool names collide after Copilot normalization")
		}
		mapping.OriginalToWire[name], mapping.WireToOriginal[name] = name, name
	}
	for _, name := range names {
		if name == "" || mapping.OriginalToWire[name] != "" {
			continue
		}
		for attempt := 0; ; attempt++ {
			hash := sha256.Sum256([]byte(fmt.Sprintf("%d:%s", attempt, name)))
			wire := "kobashi_agy_" + hex.EncodeToString(hash[:])[:52]
			if previous := mapping.WireToOriginal[wire]; previous == "" || previous == name {
				mapping.OriginalToWire[name], mapping.WireToOriginal[wire] = wire, name
				break
			}
		}
	}
	return mapping, nil
}

func (n Names) Wire(name string) string {
	if value := n.OriginalToWire[name]; value != "" {
		return value
	}
	return name
}

func (n Names) Original(name string) string {
	if value := n.WireToOriginal[name]; value != "" {
		return value
	}
	return name
}

func (n Names) Changed() object {
	out := object{}
	for wire, original := range n.WireToOriginal {
		if wire != original {
			out[wire] = original
		}
	}
	return out
}

type object = map[string]any
