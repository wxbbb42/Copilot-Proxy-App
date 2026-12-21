package bridge

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wxbbb42/Copilot-Proxy-App/internal/activity"
	"github.com/wxbbb42/Copilot-Proxy-App/internal/brand"

	configfile "github.com/wxbbb42/Copilot-Proxy-App/internal/config"
	"github.com/wxbbb42/Copilot-Proxy-App/internal/copilot"
)

type Ports struct{ Codex, Control, Claude, Grok, Antigravity, WorkBuddy int }
type Options struct {
	Home, CodexHome, WorkBuddyHome, Executable, AppPath, Version, ControlToken string
	ReleaseDate                                                                string
	Ports                                                                      Ports
	Desktop                                                                    bool
	Client                                                                     *http.Client
	NativeCatalog                                                              func(context.Context, string) ([]object, error)
	Startup                                                                    func(bool) error
	ReadEnvironment                                                            func(string) (*string, error)
	WriteEnvironment                                                           func(string, *string) error
}
type Settings struct {
	StartAtLogin bool `json:"startAtLogin"`
	CloseToTray  bool `json:"closeToTray"`
}
type session struct {
	Token        string `json:"github_token"`
	Username     string `json:"username"`
	Codex        bool   `json:"codexEnabled"`
	Claude       bool   `json:"claudeEnabled"`
	Grok         bool   `json:"grokEnabled"`
	GrokRevision string `json:"grokRevision"`
	Antigravity  bool   `json:"antigravityEnabled"`
	WorkBuddy    bool   `json:"workbuddyEnabled"`
	Method       string `json:"authMethod"`
}
type App struct {
	admission                     admission
	meter                         *activity.Meter
	imageSummary                  string
	modelRefresh                  refreshState // protected by mu
	workbuddyHistory              *workbuddyChatHistory
	stateReady                    bool
	usageRefreshing               bool
	usageRefreshGeneration        uint64
	options                       Options
	mu                            sync.RWMutex
	actions, tokenMu, discoveryMu sync.Mutex
	usageMu                       sync.Mutex
	state                         session
	bearer                        string
	expiry                        float64
	settings                      Settings
	settingsError, lastError      string
	usage                         object
	usageAt                       time.Time
	rawModels                     []object
	rawAt                         time.Time
	accountGeneration             uint64
	lastEffort                    object
	appearance                    string
	models                        *modelRegistry
	client                        *http.Client
	ctx                           context.Context
	cancel                        context.CancelFunc
	servers                       []*http.Server
	wg                            sync.WaitGroup
	stopOnce                      sync.Once
	stopError                     error
	watchOnce                     sync.Once
	closed                        chan struct{}
	imageCtx                      context.Context
	imageCancel                   context.CancelFunc
	claudeCtx, grokCtx            context.Context
	claudeCancel, grokCancel      context.CancelFunc
	antigravityCtx                context.Context
	antigravityCancel             context.CancelFunc
	workbuddyCtx                  context.Context
	workbuddyCancel               context.CancelFunc
	passiveSession                bool
}

func New(options Options) (*App, error) {
	if options.Home == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		options.Home = home
	}
	if options.CodexHome == "" {
		options.CodexHome = os.Getenv("CODEX_HOME")
		if options.CodexHome == "" {
			options.CodexHome = filepath.Join(options.Home, ".codex")
		}
	}
	if options.Ports == (Ports{}) {
		options.Ports = Ports{Codex: 18921, Control: 18922, Claude: 18923, Grok: 18924, Antigravity: 18925, WorkBuddy: 18926}
	}
	if options.ControlToken == "" {
		options.ControlToken = rand.Text()
	}
	if options.Client == nil {
		options.Client = newHTTPClient()
	}
	ctx, cancel := context.WithCancel(context.Background())
	a := &App{options: options, ctx: ctx, cancel: cancel, client: options.Client, settings: Settings{false, true}, appearance: "system", closed: make(chan struct{}), stateReady: true}
	a.imageCtx, a.imageCancel = context.WithCancel(ctx)
	a.claudeCtx, a.claudeCancel = context.WithCancel(ctx)
	a.grokCtx, a.grokCancel = context.WithCancel(ctx)
	a.antigravityCtx, a.antigravityCancel = context.WithCancel(ctx)
	a.workbuddyCtx, a.workbuddyCancel = context.WithCancel(ctx)
	a.models = newModelRegistry(a)
	data, err := configfile.ReadOptional(a.path("settings.json"))
	if err == nil && data != nil {
		var patch object
		if err = json.Unmarshal(data, &patch); err == nil {
			a.settings, err = patchSettings(a.settings, patch)
		}
	}
	if err != nil {
		a.settingsError = err.Error()
		a.report(err)
	}
	data, err = configfile.ReadOptional(a.path("appearance.json"))
	if err == nil && data != nil {
		var value string
		if err = json.Unmarshal(data, &value); err == nil && contains([]string{"system", "light", "dark"}, value) {
			a.appearance = value
		}
	}
	if err != nil {
		a.report(err)
	}
	return a, nil
}
func (a *App) ControlToken() string    { return a.options.ControlToken }
func (a *App) ControlURL() string      { return fmt.Sprintf("http://127.0.0.1:%d", a.options.Ports.Control) }
func (a *App) Closed() <-chan struct{} { return a.closed }
func (a *App) path(name string) string {
	return filepath.Join(a.options.Home, brand.StateDirectory, name)
}
func (a *App) report(err error) {
	if err == nil {
		return
	}
	log.Printf("Bifröst: %v", err)
	a.mu.Lock()
	a.lastError = err.Error()
	a.mu.Unlock()
}
func (a *App) Start() error {
	ports := &a.options.Ports
	endpoints := []struct {
		port    *int
		handler http.HandlerFunc
	}{
		{&ports.Codex, a.tracked("codex", a.codex)}, {&ports.Control, a.control}, {&ports.Claude, a.tracked("claude", a.claudeGateway)},
		{&ports.Grok, a.tracked("grok", a.grokGateway)}, {&ports.Antigravity, a.tracked("antigravity", a.antigravityGateway)}, {&ports.WorkBuddy, a.tracked("workbuddy", a.workbuddyGateway)},
	}
	listeners := []net.Listener{}
	for _, endpoint := range endpoints {
		port := *endpoint.port
		listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err != nil {
			for _, l := range listeners {
				l.Close()
			}
			return fmt.Errorf("port %d is already in use; quit the existing Bifröst yourself before switching versions: %w", port, err)
		}
		listeners = append(listeners, listener)
	}
	// Publish ephemeral ports only after every listener has bound successfully.
	for i, endpoint := range endpoints {
		*endpoint.port = listeners[i].Addr().(*net.TCPAddr).Port
	}
	// Listening is not evidence of a signed-out session. Publish an explicit
	// unknown state until the local account snapshot has been read.
	a.mu.Lock()
	a.stateReady = false
	a.passiveSession = false
	a.mu.Unlock()
	for i, endpoint := range endpoints {
		server := &http.Server{Handler: endpoint.handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 90 * time.Second,
			BaseContext: func(net.Listener) context.Context { return a.ctx }}
		a.servers = append(a.servers, server)
		a.wg.Add(1)
		go func() {
			defer a.wg.Done()
			if err := server.Serve(listeners[i]); err != nil && !errors.Is(err, http.ErrServerClosed) {
				a.report(err)
			}
		}()
	}
	a.wg.Add(1)
	go func() { defer a.wg.Done(); a.initialize() }()
	return nil
}
func (a *App) initialize() {
	a.actions.Lock()
	defer a.actions.Unlock()
	if a.ctx.Err() != nil {
		return
	}
	saved, sessionError := a.readStartupSession()
	if sessionError != nil {
		log.Printf("Bifröst: %v", sessionError)
	}
	a.mu.Lock()
	a.state = saved
	a.meter = a.meterFor(saved)
	if sessionError != nil {
		a.lastError = sessionError.Error()
	}
	a.stateReady = true
	a.mu.Unlock()
	// The native window can now choose connected versus signed out. Slow OS
	// registration, model validation and configuration work happen afterwards.
	var err error
	if a.options.Desktop && a.settingsError == "" && a.Settings().StartAtLogin {
		settings := a.Settings()
		if err = a.configureStartup(settings.StartAtLogin); err == nil {
			err = configfile.WriteJSON(a.path("settings.json"), settings)
		}
		if err != nil {
			a.report(err)
			a.mu.Lock()
			a.settingsError = err.Error()
			a.mu.Unlock()
		}
	}
	if !saved.Antigravity || sessionError != nil || saved.Token == "" {
		if e := a.restoreAntigravity(); e != nil {
			a.report(e)
		}
	}
	if !saved.WorkBuddy || sessionError != nil || saved.Token == "" {
		if e := a.restoreWorkBuddy(); e != nil {
			a.report(e)
		}
	}
	if sessionError != nil || saved.Token == "" {
		return
	}
	a.models.setAccount(saved.Token)
	// Desktop snapshots its model capabilities on launch. Publish them before
	// any potentially long-running Codex capability checks.
	if saved.Claude {
		if err = a.injectClaude(); err != nil {
			a.report(err)
		}
	}
	if saved.Antigravity {
		if err = a.injectAntigravity(a.ctx); err != nil {
			a.report(err)
		}
	}
	if saved.WorkBuddy {
		if err = a.injectWorkBuddy(a.ctx); err != nil {
			a.report(err)
		}
	}
	if saved.Codex {
		if err = a.injectCodex(); err != nil {
			a.report(err)
		}
	}
	if saved.Grok {
		if err = a.prepareGrok(); err != nil {
			a.report(err)
		}
	}
	a.startWatcher()
}

func (a *App) Stop() error {
	var result error
	a.stopOnce.Do(func() {
		started := time.Now()
		log.Printf("Bifröst shutdown: cancelling bridge services")
		a.mu.Lock()
		a.cancel()
		a.imageSummary = ""
		a.workbuddyHistory = nil
		a.mu.Unlock()
		a.models.pause()

		log.Printf("Bifröst shutdown: waiting for active control action")
		a.actions.Lock()
		a.actions.Unlock()
		log.Printf("Bifröst shutdown: closing %d listeners", len(a.servers))
		for _, server := range a.servers {
			if err := server.Close(); err != nil {
				result = errors.Join(result, err)
			}
		}
		a.wg.Wait()
		a.models.wg.Wait()
		a.flushInsights()
		log.Printf("Bifröst shutdown: workers stopped; restoring managed configuration")
		a.actions.Lock()
		a.mu.RLock()
		state, passive := a.state, a.passiveSession
		a.mu.RUnlock()
		if !passive {
			if state.Codex {
				result = errors.Join(result, a.restoreCodex())
			}
			if state.Claude {
				result = errors.Join(result, a.restoreClaude())
			}
			if state.Antigravity {
				result = errors.Join(result, a.restoreAntigravity())
			}
			if state.WorkBuddy {
				result = errors.Join(result, a.restoreWorkBuddy())
			}
		}
		a.actions.Unlock()
		a.stopError = result
		a.report(result)
		close(a.closed)
		log.Printf("Bifröst shutdown: complete in %s", time.Since(started).Round(time.Millisecond))
	})
	return a.stopError
}

func (a *App) request(ctx context.Context, method, address string, body []byte, h http.Header) (*http.Response, error) {
	inference := method == "POST" && strings.HasPrefix(address, "https://api.githubcopilot.com/")
	if inference {
		ctx = traceInference(ctx)
	}
	res, err := copilot.Do(a.client, ctx, method, address, body, h)
	if inference {
		activity.Observe(ctx, res)
	}
	return res, err
}
