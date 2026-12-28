package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	configfile "github.com/wxbbb42/Copilot-Proxy-App/internal/config"
	agymodel "github.com/wxbbb42/Copilot-Proxy-App/internal/providers/antigravity"
)

// Only Enterprise Gateway fields are owned. Google credentials, keychain,
// sessions, MCP, plugins and userSettings remain entirely client-owned.
type antigravityJournal struct {
	Version  int    `json:"version"`
	Original []byte `json:"original"`
	Applied  []byte `json:"applied"`
	Injected object `json:"injected"`
}

func (a *App) antigravityConfigPath() string {
	if a.googleProfile {
		return filepath.Join(a.antigravityProfileHome(), ".gemini", "antigravity-cli", "settings.json")
	}
	return filepath.Join(a.antigravityProfileHome(), ".gemini", "config", "config.json")
}

func (a *App) antigravityUserConfigPath() string {
	return filepath.Join(a.options.Home, ".gemini", "config", "config.json")
}

func (a *App) antigravityProfileRoot() string {
	if a.googleProfile {
		return a.path("antigravity-google")
	}
	return a.path("antigravity-profile")
}
func (a *App) antigravityProfileHome() string {
	return filepath.Join(a.antigravityProfileRoot(), "home")
}
func (a *App) antigravityElectronData() string {
	return filepath.Join(a.antigravityProfileRoot(), "electron-data")
}

// Select the protocol at preparation time, independently of the generated
// client config. GenAI is Antigravity's native Gemini contract and preserves
// hosted search, tool-result images and thought signatures. OpenAI remains an
// explicit compatibility option.
func (a *App) antigravityWireProtocol() (string, error) {
	b, err := configfile.ReadOptional(a.path("antigravity-wire.json"))
	if err != nil {
		return "", err
	}
	if b == nil {
		return "genai", nil
	}
	pref, err := readObject(bytes.NewReader(b), 4096)
	if err != nil || len(pref) != 1 || (pref["wireProtocol"] != "openai" && pref["wireProtocol"] != "genai") {
		return "", errors.New("antigravity-wire.json must specify wireProtocol openai or genai")
	}
	return str(pref["wireProtocol"]), nil
}

func antigravitySameValue(a, b any) bool { return bytes.Equal(jsonBytes(a), jsonBytes(b)) }

func antigravityReadConfig(path string) (object, []byte, error) {
	delays := []time.Duration{20 * time.Millisecond, 50 * time.Millisecond, 100 * time.Millisecond, 200 * time.Millisecond}
	for attempt := 0; ; attempt++ {
		info, err := os.Lstat(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, nil, err
		}
		if err == nil && !info.Mode().IsRegular() {
			return nil, nil, errors.New("Antigravity config.json must be a regular file; it was left unchanged")
		}
		data, err := configfile.ReadOptional(path)
		if err != nil {
			return nil, nil, err
		}
		if data == nil {
			return object{}, nil, nil
		}
		v, err := readObject(bytes.NewReader(data), 8<<20)
		if err == nil {
			return v, data, nil
		}
		var syntax *json.SyntaxError
		if attempt < len(delays) && (errors.As(err, &syntax) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)) {
			time.Sleep(delays[attempt])
			continue
		}
		return nil, data, errors.New("Antigravity config.json must be valid JSON; it was left unchanged")
	}
}

func (a *App) antigravityJournal() (*antigravityJournal, error) {
	data, err := configfile.ReadOptional(a.path("antigravity-config-state.json"))
	if err != nil || data == nil {
		return nil, err
	}
	var journal antigravityJournal
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	if d.Decode(&journal) != nil || d.Decode(new(any)) != io.EOF || journal.Version != 1 || journal.Injected == nil || len(journal.Applied) == 0 {
		return nil, errors.New("Invalid Antigravity ownership journal; files were left unchanged")
	}
	if len(journal.Injected) == 0 {
		return nil, errors.New("Invalid Antigravity ownership journal")
	}
	for field := range journal.Injected {
		if field != "gateway" && field != "models" {
			return nil, errors.New("Invalid Antigravity ownership journal")
		}
	}
	return &journal, nil
}

func (a *App) injectAntigravity(parent context.Context) error {
	state := a.snapshot()
	if !state.Antigravity || state.Token == "" {
		return nil
	}
	// 3.1 beta.1 wrote the gateway into the user's default profile. Restore
	// that legacy ownership first so the personal Google window remains intact;
	// the current bridge is written only into Bifröst's managed profile below.
	if err := a.restoreAntigravity(); err != nil {
		return err
	}
	ctx, cancel, stale := a.bindSession(parent, "antigravity")
	defer cancel()
	raw, err := a.discoverStrict(ctx, false)
	if err != nil {
		return fmt.Errorf("Antigravity model discovery: %w", err)
	}
	protocol, err := a.antigravityWireProtocol()
	if err != nil {
		return err
	}
	routes := agymodel.Models(raw)
	models, err := agymodel.ConfigModels(routes, protocol)
	if err != nil {
		return errors.New("This Copilot account has no compatible Gemini models for Antigravity")
	}
	if stale() || ctx.Err() != nil || a.snapshot().Token != state.Token || !a.snapshot().Antigravity {
		return errors.New("Antigravity session changed during preparation")
	}
	key, err := a.localGatewayKey("antigravity-gateway.key", true)
	if err != nil {
		return err
	}
	path := a.antigravityConfigPath()
	live, before, err := antigravityReadConfig(path)
	if err != nil {
		return err
	}
	injected := object{"gateway": object{"enabled": true, "url": a.antigravityBase(), "apiKey": key, "wireProtocol": protocol}, "models": models}
	if a.googleProfile {
		// Leave Google login and the enterprise profile entirely client-owned.
		custom, err := a.googleModelSettings(live, routes)
		if err != nil {
			return err
		}
		injected = object{"customModelsConfig": custom}
	}
	unchanged := true
	for field, value := range injected {
		if !antigravitySameValue(live[field], value) {
			unchanged = false
			break
		}
	}
	if unchanged {
		return nil
	}
	for field, value := range injected {
		live[field] = value
	}
	after, err := json.MarshalIndent(live, "", "  ")
	if err != nil {
		return err
	}
	after = append(after, '\n')
	current, err := configfile.ReadOptional(path)
	if err == nil && !bytes.Equal(current, before) {
		err = errors.New("Antigravity config.json changed during preparation; it was left unchanged")
	}
	if err == nil && (stale() || ctx.Err() != nil) {
		err = errors.New("Antigravity session changed during preparation")
	}
	if err == nil {
		err = configfile.WriteAtomic(path, after)
	}
	if err != nil {
		return err
	}
	return nil
}

func (a *App) restoreAntigravity() error {
	journal, err := a.antigravityJournal()
	if err != nil || journal == nil {
		return err
	}
	path := a.antigravityUserConfigPath()
	live, before, err := antigravityReadConfig(path)
	if err != nil {
		return err
	}
	// A user-deleted file stays deleted; restoring does not recreate it.
	if before == nil {
		return configfile.RemoveOptional(a.path("antigravity-config-state.json"))
	}
	previous := object{}
	if journal.Original != nil {
		previous, err = readObject(bytes.NewReader(journal.Original), 8<<20)
		if err != nil {
			return errors.New("Invalid Antigravity recovery baseline; files were left unchanged")
		}
	}
	changed, unresolved := false, object{}
	for _, field := range []string{"gateway", "models"} {
		if !antigravitySameValue(live[field], journal.Injected[field]) {
			// A user/client removal is already a successful restoration when the
			// original profile did not contain this field. Otherwise keep the
			// recovery evidence instead of silently abandoning the baseline.
			if _, present := live[field]; present {
				unresolved[field] = journal.Injected[field]
			} else if _, originallyPresent := previous[field]; originallyPresent {
				unresolved[field] = journal.Injected[field]
			}
			continue
		}
		if v, ok := previous[field]; ok {
			live[field] = v
		} else {
			delete(live, field)
		}
		changed = true
	}
	if changed {
		after := journal.Original
		if !bytes.Equal(before, journal.Applied) || after == nil {
			after, err = json.MarshalIndent(live, "", "  ")
			if err != nil {
				return err
			}
			after = append(after, '\n')
		}
		current, e := os.ReadFile(path)
		if e != nil {
			return e
		}
		if !bytes.Equal(current, before) {
			return errors.New("Antigravity config.json changed during restoration; it was left unchanged")
		}
		if err = configfile.WriteAtomic(path, after); err != nil {
			return err
		}
	}
	if len(unresolved) > 0 {
		journal.Injected = unresolved
		journal.Applied = before
		if err := configfile.WriteJSON(a.path("antigravity-config-state.json"), journal); err != nil {
			return err
		}
		return errors.New("Antigravity's previous gateway settings changed outside Bifröst; the personal profile was left unchanged and recovery evidence was kept")
	}
	return configfile.RemoveOptional(a.path("antigravity-config-state.json"))
}
