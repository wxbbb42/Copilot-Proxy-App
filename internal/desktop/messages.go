package desktop

import (
	"encoding/json"
	"strings"

	"github.com/wxbbb42/Copilot-Proxy-App/assets"
	"github.com/wxbbb42/Copilot-Proxy-App/internal/providers"
)

var launchMessages = func() map[string]string {
	messages := map[string]string{}
	_ = json.Unmarshal(assets.NativeMessages, &messages)
	return messages
}()

func launchName(path string) string {
	if p, ok := providers.ForAction(path); ok && p.Open() == path {
		return p.Name
	}
	return ""
}

func launchError(path, code string) string {
	name := launchName(path)
	if name == "" {
		return code
	}
	message := launchMessages[code]
	if message == "" {
		message = launchMessages["launch_failed"]
	}
	return strings.ReplaceAll(message, "{app}", name)
}
