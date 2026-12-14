package bridge

import (
	"errors"
	"fmt"

	configfile "github.com/wxbbb42/Copilot-Proxy-App/internal/config"
)

func (a *App) configureStartup(enabled bool) error {
	if a.options.Startup != nil {
		return a.options.Startup(enabled)
	}
	return configureStartup(a.options, enabled)
}
func patchSettings(previous Settings, patch object) (Settings, error) {
	if patch == nil {
		return previous, errors.New("settings must be a JSON object")
	}
	next := previous
	for key, value := range patch {
		b, ok := value.(bool)
		if !ok {
			return previous, fmt.Errorf("%s must be a boolean", key)
		}
		switch key {
		case "startAtLogin":
			next.StartAtLogin = b
		case "closeToTray":
			next.CloseToTray = b
		default:
			return previous, fmt.Errorf("unknown setting: %s", key)
		}
	}
	return next, nil
}
func (a *App) saveSettings(patch object) error {
	a.mu.RLock()
	previous := a.settings
	retry := a.settingsError != ""
	a.mu.RUnlock()
	next, err := patchSettings(previous, patch)
	if err != nil {
		return err
	}
	change := next.StartAtLogin != previous.StartAtLogin || retry
	if change && a.options.Desktop {
		if err = a.configureStartup(next.StartAtLogin); err != nil {
			return err
		}
	}
	if err = configfile.WriteJSON(a.path("settings.json"), next); err != nil {
		if change && a.options.Desktop {
			a.report(a.configureStartup(previous.StartAtLogin))
		}
		return err
	}
	a.mu.Lock()
	a.settings = next
	a.settingsError = ""
	a.mu.Unlock()
	return nil
}
func (a *App) Settings() Settings { a.mu.RLock(); defer a.mu.RUnlock(); return a.settings }
