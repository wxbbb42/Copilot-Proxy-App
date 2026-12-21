# Bifröst architecture

Read [AGENTS.md](../AGENTS.md) for project rules and [the capability ledger](FEATURE_UPDATES.md) for the current behavioral baseline.

## From a click to a running service

1. The Cocoa launcher starts the Go core as a child. Windows links its Win32 UI into the core executable. Both read [the provider registry](../assets/providers.json) in display order.
2. A native control sends a request to the local control API. [control.go](../internal/bridge/control.go) handles the HTTP boundary and serializes changes. [provider_actions.go](../internal/bridge/provider_actions.go) applies the relevant client policy.
3. [App](../internal/bridge/app.go) pairs listeners with handlers and coordinates startup and shutdown. Each gateway keeps its native protocol, configuration ownership and service lifetime. The WorkBuddy editions share one control and keep separate configuration targets.
4. Client requests use provider-specific routes and the shared Copilot transport. The response adapter restores client model and tool names before returning data to the requesting client.

## Where changes belong

| Concern | Source |
| --- | --- |
| Executable modes and process ownership | [cmd/bifrost](../cmd/bifrost) |
| Provider metadata, model eligibility and routes | [internal/providers](../internal/providers) |
| Shared model limits, ranking and effort metadata | [internal/models](../internal/models) |
| Account-scoped discovery, probes and cache | [discovery.go](../internal/bridge/discovery.go), [model_probe.go](../internal/bridge/model_probe.go), [models.go](../internal/bridge/models.go) |
| HTTP transport helpers and atomic file operations | [internal/copilot](../internal/copilot), [internal/config](../internal/config) |
| JSON, tool schemas, event framing and Responses stream normalization | [internal/protocol](../internal/protocol) |
| Stateful provider gateways, client profiles and lifecycle | [internal/bridge](../internal/bridge) |
| Cocoa controls, actions, menus and window lifecycle | [macos/Sources](../macos/Sources) |
| Win32 rendering and command bindings | [internal/desktop](../internal/desktop) |
| Package staging, verification and publication | [cmd/build](../cmd/build) |

Provider packages operate on model data without importing the application. The bridge owns mutable state and lock ordering. Shared protocol code stays independent of provider packages. Integration tests in the bridge exercise the assembled behavior, including historical [fixtures](../internal/bridge/testdata).

## Extending the provider list

The registry defines the stable ID, display name, menu image and launch support field. The native adapters derive the toggle and launch routes from the ID. Bind native selectors in [Providers.swift](../macos/Sources/Providers.swift) and control IDs in [providers_windows.go](../internal/desktop/providers_windows.go). Add the gateway, status fields, lifecycle and ownership tests together. Review the fixed five-row layout on both platforms when changing the row count.

The [Cocoa build manifest](../macos/manifest.json) lists shared Swift sources and resources. Production supplies [main.swift](../macos/main.swift). Each test supplies its own entry point in a temporary bundle. The historical WebKit reference and [legacy JavaScript](../legacy/README.md) remain development tools.

## Compatibility

See [naming and compatibility](BRANDING.md) for the complete mapping. The application name is Bifröst. Installer filenames use ASCII. The existing bundle ID, startup keys, local state directory, environment names, configuration ownership markers and provider IDs remain stable. These identities allow upgrades to find and restore existing settings. The two app names share one installation state.
