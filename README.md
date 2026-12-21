# Bifröst

<img src="assets/bifrost.png" alt="A star above the three paths of Bifröst" width="92">

In Norse mythology, Bifröst is the rainbow bridge between Midgard and Asgard.
This desktop app bridges your local AI clients and the models available through
your GitHub Copilot account. It runs natively on Apple Silicon macOS and Windows x64.

## Stable downloads · Bifröst 3.5.0

Bifröst continues [Kobashi](https://github.com/xjin6/kobashi) in this fork.
See the [release notes](docs/releases/3.5.0.md), [upgrade compatibility](docs/BRANDING.md), [architecture guide](docs/ARCHITECTURE.md)
and [build instructions](#build-and-test).

| Platform | Download | Installation |
| --- | --- | --- |
| Apple Silicon, macOS 12+ | [Bifrost-macOS.zip](https://github.com/wxbbb42/Copilot-Proxy-App/releases/download/v3.5.0/Bifrost-macOS.zip) | Extract outside the checkout and move `Bifröst.app` to Applications. |
| Windows 10/11 x64 | [Bifrost.exe](https://github.com/wxbbb42/Copilot-Proxy-App/releases/download/v3.5.0/Bifrost.exe) | Run the standalone executable. |

[SHA-256 checksums](https://github.com/wxbbb42/Copilot-Proxy-App/releases/download/v3.5.0/SHA256SUMS.txt)

**Upgrading from Kobashi** — Quit the previous app normally before opening Bifröst.
Both names share settings, client profiles, startup registration and local ports.
Keep `~/.kobashi` in place. If Start at login still points to the old installation,
turn it off and back on in Bifröst after moving the app.
Existing WorkBuddy models may retain their Kobashi IDs for conversation continuity.

## Quick start

1. Open Bifröst and connect your GitHub account.
2. Enable the bridges you want to use.
3. Click the Claude, Codex, Grok, Antigravity, or WorkBuddy icon to open the corresponding desktop app.
4. Start a new client session and select one of the models available to your
   Copilot account.

After connecting, open a new terminal window before starting the `codex` or
`claude` CLI so it inherits the bridge environment.

## Live activity and insights · 3.5.0

- **Live activity.** Each enabled client shows Idle or its request phase and elapsed time. Overlapping requests show a count, with recent failures and stalls kept visible. Open Usage Insights → Details to inspect individual live requests. A model ID appears when the bridge knows the catalog entry. Thinking requires an explicit reasoning event. Stalled means no observed progress for 45 seconds. SSE heartbeats do not count as progress. This indicator never cancels or repeats the request.
- **Usage Insights.** Click the bar chart beside Refresh Models. Select Today or 7 days to compare local calendar periods. Details shows the top three known models, failures, cancellations and Codex upload savings. First byte measures mean time from the incoming request to the first successful upstream response body bytes. Success divides completed requests by all requests, including failed, incomplete and canceled ones. Token coverage shows how many requests supplied usage. Short requests can finish between dashboard polls.
- **Quick access.** The macOS status menu and Windows tray show activity, current credit usage when available, provider switches, Usage Insights, Refresh Models, Settings and Check for Updates. The window also has a More (…) menu. Use ⌘I, ⌘R and ⌘, on macOS or Ctrl+I, Ctrl+R and Ctrl+, on Windows. Esc returns from Insights or Settings. Settings exposes Start at login and Close to system tray.
- **Check for Updates.** A manual check reads the public GitHub latest-release redirect without sending your GitHub or Copilot credentials. A newer stable version offers a link to the official release. Downloads, installation and restart remain manual.

**Leaving a session.** When you quit from the app with requests in flight, you can wait, quit immediately or cancel. Waiting temporarily rejects new inference calls with HTTP 503. Choose Cancel quit to resume. Pausing or disconnecting warns about affected requests. If a disconnect only partially succeeds, restored clients stay paused while you retry the remainder. Forced OS shutdown and externally terminating the process cannot offer this protection.

An expired sign-in code returns you to Connect. You can also cancel while waiting. Token entry is marked invalid only for a rejected token. Refresh Models warns about potential probe costs on the first manual Codex refresh of the session. A Reopen label can persist after an automatic model change until the next manual report.

Usage counts local client requests reaching inference, grouping internal retries under one request. Model discovery, capability probes and local control operations are excluded. Token figures reflect readable upstream usage fields only. Missing or oversized metadata, interrupted streams and multi-call tools can leave totals incomplete. Use Copilot's credit counter for billing.

The desktop bridge keeps daily totals per client and known model ID in a local `~/.kobashi/usage-<account-hash>.json` file. The active account retains today and the previous six days, with pruning on load and flush. An inactive account's file remains until that account is used again. The activity recorder stores no prompts, responses, images, credentials or per-request history. Missing account identity or unreadable storage falls back to session-only data.

## Refresh models

Click **Refresh models** next to the theme button while connected. The app requests a fresh Copilot catalog and reports results for enabled bridges. Gold **+N new** labels count new model IDs. The report names up to three additions per client. The first check establishes a baseline, and switching accounts clears it.

The app also checks after startup and every six hours while connected. After sleep it catches up on the next watcher tick if a check is due. A failed catalog fetch keeps the working list and schedules a retry in 15 minutes. Launchers check the relevant client catalog and may reuse a recent one-minute snapshot.

- **Codex** reuses successful checks when model and capability signatures match. New or changed models must pass a real streaming tool-call check. Manual refresh can retry unsuccessful checks. **These checks can consume Copilot credits.** After verification, fully quit and reopen Codex to load its new picker.
- **Claude Desktop**, **Grok**, and the managed **Antigravity** window may need reopening. Claude Code can query the gateway directly. A personal Claude profile stays untouched. A Grok profile that has never been launched is prepared on first launch.
- **WorkBuddy** and **WorkBuddy AI** can hot-load changes to the managed entries in supported profiles.

Bifröst never restarts a client. A catalog update cannot enable models outside your account or organization policy.

## Codex image history

Bifröst first tries to shrink large inline PNG and JPEG images in the outbound Responses request. It preserves the saved Codex transcript and never downloads a remote image for compaction.

- Up to 24 MiB and 64 images, this step forwards the original bytes. Above 24 MiB, it first tries full-resolution recompression on older images. Above 28 MiB it can also reduce resolution. A count over 64 requires removing image slots regardless of size.
- When an inline image must be removed, the agent receives a short notice in its place. The notice asks it to avoid guessing and to request a new attachment only if needed. Generated-image calls keep their metadata and clear the omitted result.
- Bifröst prioritizes the last image in the most recent user message. If the request is still too large, the bridge returns a size error. Compact the conversation or reduce attachments and tool output. The bridge does not retry a 413 automatically.
- **About Bifröst** shows the last adjusted request size and the number of images retained.

### Image privacy

Image compaction runs entirely in memory for the current request. It creates no image files, recovery links or cross-request image cache. Each request is processed independently. Only aggregate sizes and counts are logged. Codex retains control of its original conversation. This change does not affect saving outputs from explicit image generation or editing.

## What Bifröst includes

### OpenAI Codex

- Account-aware model discovery with an online streaming tool-call check before a
  new model enters the picker.
- Model-specific reasoning levels, context limits, Ultra support, and verified
  same-model Fast routing.
- Copilot-backed image generation and editing. Bifröst uses Codex's native image
  tool when available and supplies the managed `kobashi_image` MCP fallback when
  the client hides that tool.
- [Image history compaction](#codex-image-history) reduces large requests while preserving text, tool calls and reasoning state.
- Native ChatGPT account and workspace login remain available while inference is
  routed through Bifröst.

Codex reads its model and tool snapshots at process or thread startup. Fully quit
and reopen Codex after a model-directory update. Start a new chat after installing
a version that adds a new MCP tool.

### Claude Code and Claude Desktop

- Anthropic-compatible Messages gateway with streaming, images, tool calls, and
  tool-result translation.
- Dynamic mapping from the Claude model picker to compatible Copilot models and
  their supported reasoning levels.
- Claude Code WebSearch through Copilot-hosted search, including source links.

### Grok Build

- A local OpenAI-compatible gateway for enabled xAI Grok models.
- On macOS, the Grok icon launches a managed desktop profile whose model choices
  and reasoning levels follow the connected Copilot account.
- On Windows, the product distributed as Grok Build is an Anysphere-signed
  Cursor shell. Bifröst verifies that exact Grok-branded identity, then launches
  a separate Bifröst user-data/extensions profile with the current private-
  inference contract. A normal Cursor or personal Grok Build profile is never
  repurposed or foregrounded as the managed window.
- Grok voice, Imagine, and other official services continue to use Grok's own
  connections.

### Antigravity

- An opt-in bridge for Copilot-enabled Gemini models, including Gemini 4 Neon when
  available on the connected account. Models, context limits and reasoning levels
  come from the Copilot catalog.
- Uses Antigravity's native Gemini GenAI contract by default, following the
  official CC Switch configuration and preserving tool-result images, thinking
  parts and thought signatures. Chat Completions remains an explicit compatibility
  mode, following the
  [official CC Switch adapter](https://github.com/farion1231/cc-switch/blob/6e02dfff0a4772196b0be39364c48967f9dd7cdc/src-tauri/src/proxy/providers/agy.rs).
  Set `~/.kobashi/antigravity-wire.json` to
  `{"wireProtocol":"genai"}` or `{"wireProtocol":"openai"}` to select explicitly.
  Reopen the managed window from Bifröst after the gateway settings are prepared.
- Selecting a reasoning level maps `model@level` to the Copilot model's advertised
  `reasoning_effort`. The current Neon catalog exposes Low, Medium, High and XHigh;
  Bifröst does not invent or silently downgrade levels.
- Both routes add an empty `properties` map when a function's root schema is
  `type: object` and omits that field. Copilot Gemini rejects the desktop
  client's zero-argument `list_plugin_accounts` declaration without it. This
  keeps every tool, its arguments and its permissions intact.
- Antigravity 2.38 currently declares 18 built-in client tools in an empty
  workspace. Bifröst preserves all 18. `search_web` uses Copilot hosted Web
  Search for its separate search-utility request, validates returned URLs and
  supplies the summary and sources back to Neon. The final answer, reasoning
  and tool choice remain on the selected Gemini model.
- Keeps the normal Antigravity Desktop profile, Google login and conversations
  untouched. Bifröst opens a second managed Desktop profile with its own Electron
  data, HOME and `.gemini` directory for Copilot inference. Both windows can run at
  the same time. Antigravity cannot combine personal Google auth and Enterprise
  Gateway in one window; Bifröst therefore does not merge their entitlements.
- A beta.1 global gateway injection is surgically restored on upgrade before the
  managed profile is created. If those fields were edited externally, Bifröst keeps
  its recovery evidence and asks for review instead of overwriting them.

The managed profile's built-in tools cover workspace I/O, commands, workflows,
agent orchestration, scheduling, questions and web search. Optional MCP tools are
added dynamically by Antigravity and therefore have no fixed count. Google-account
plugin services, Marketplace entitlements and Voice still require Antigravity's
own login and are not acquired from a Copilot model entitlement. Other hosted
Gemini tools, Google file/cache references, and binary non-image inputs remain
unsupported. `countTokens` is a local estimate, not the upstream model's exact
tokenizer. See [third-party notices](THIRD_PARTY_NOTICES.md).
The upstream error is returned to the managed client. Local diagnostics retain
only status/code/parameter plus a content-free request shape summary; prompts,
tool names/descriptions, schema property names and credentials are not logged.
Desktop/MCP function names that Chat Completions cannot accept are represented by
stable wire aliases and restored before Antigravity sees them. The GenAI adapter
removes JSON Schema dialect metadata without changing real parameter properties.

### WorkBuddy and WorkBuddy AI

- An opt-in Responses gateway on `127.0.0.1:18926` publishes the current Copilot
  account's streaming, tool-capable Responses models and verified Google
  Gemini/Neon Chat models. WorkBuddy always sees its native Responses contract;
  Chat-only Neon is converted inside Bifröst with reasoning opaque data, tool
  images and Gemini thought signatures preserved across turns. Model limits,
  vision support and reasoning levels come from the live Copilot catalog.
- Bifröst adds owned custom-model rows to each installed or already-created
  WorkBuddy profile. The domestic client uses `~/.workbuddy/models.json`; the
  international WorkBuddy AI client uses `~/.workbuddy-ai/models.json`. One UI
  row and toggle manage both editions without merging their profiles or adding
  another launcher icon.
  WorkBuddy keeps running its own prompts, permissions, harness, tools,
  subagents, skills, plugins, MCP servers, automations and Remote Host tools;
  Bifröst forwards the native Responses input, tool calls/results, images,
  encrypted reasoning and SSE events instead of recreating that harness.
- WorkBuddy's strict completion parser receives standard usage fields and
  `output_text.annotations`; the nonstandard object-shaped Copilot
  `cache_write_tokens_details` extension is removed only at this client boundary.
  Model entries keep their real upstream vendor, and MAI models use a
  version-pinned Microsoft artwork URL from the MIT LobeHub icon package.
- Personal login, official models, conversations, workspaces and Remote settings
  remain inside each edition's original profile. Bifröst does not touch WorkBuddy
  cookies, account files, `settings.json`, databases or Electron user data.
  This is additive inside each edition's existing window/profile, unlike
  Antigravity's mutually exclusive authentication modes.
- Both editions hot-load their model files. On disable or Bifröst Quit, only rows
  with Bifröst's semantic owner marker are removed. The v3 ownership journal
  records each target separately, tolerates each client's at-rest encryption of
  the local gateway key and refuses to overwrite fields edited while Bifröst was
  running. A multi-profile update is one logical transaction: if a later target
  or journal write fails, earlier writes from that update are restored exactly.
- WorkBuddy normally renders custom models as `name:id`. Bifröst assigns each
  owned row a stable friendly client ID identical to its display name, so the
  picker shows `GPT-5.6 Sol · Bifröst` without the appended raw ID; the gateway
  privately maps that alias back to `gpt-5.6-sol`. Legacy raw IDs remain routable,
  but WorkBuddy 5.12.3 tasks already opened on the old raw custom ID must select
  the new friendly model once (or start a new task) because client-side aliases
  do not bypass its preflight model lookup.
- The verified native Responses contract is 5.12.3 for both domestic WorkBuddy
  and international WorkBuddy AI. `WORKBUDDY_CONFIG_DIR` and
  `CODEBUDDY_CONFIG_DIR` overrides remain single-target explicit overrides.
  Automatic discovery requires the reviewed 5.12.3 active-version record/runtime
  on Windows or exact bundle/version on macOS;
  an old leftover profile directory by itself is not modified. Redirected profile
  directories or `models.json` symlinks/junctions fail closed.
  Enterprise policy may hide local custom models; Bifröst does not bypass that
  policy.
- The fifth platform row and desktop launcher are implemented for Windows and
  Apple Silicon macOS. The native app uses a compact 400×456
  logical-pixel dashboard with one continuous five-row panel; the launcher
  uses the near-full green WorkBuddy artwork inside the shared one-pixel tile
  border, hover border and amber glow; the status menu uses its separate
  monochrome template. The same icon opens the only installed edition; when both
  are already running on Windows it foregrounds the most recently stacked
  WorkBuddy window, and when neither is running it preserves WorkBuddy AI as the
  default.

### Shared behavior

- GitHub device-flow or token login, automatic Copilot token refresh, and current
  AI-credit usage in the dashboard.
- Surgical client configuration injection and restoration. Unrelated settings,
  credentials, conversation history, and user changes are preserved.
- System HTTP, HTTPS, and SOCKS proxy discovery while loopback bridge traffic stays
  direct.
- Light and dark themes, compact native windows, and desktop launch shortcuts.
- The managed Codex image MCP binds itself to the Bifröst bridge that injected it,
  so it exits after the bridge quits even while Codex remains open. Upgrading from
  a markerless 2.4.3 image MCP requires one full Codex restart to load this binding.

Closing the macOS window leaves enabled bridges running. Use **Cmd-Q**,
**Bifröst → Quit Bifröst**, or **Dock → Quit** to stop Bifröst and run its normal
configuration cleanup. Remote access remains a capability of the official Codex
client and the signed-in ChatGPT account.

## Requirements

- macOS 12+ on Apple Silicon, or Windows 10/11 x64
- A GitHub Copilot plan that includes the models or tools you want to use
- Claude Code, OpenAI Codex, Grok Build, Antigravity, WorkBuddy, or WorkBuddy AI for the corresponding bridge

Model and tool availability remains account- and organization-policy-specific.
Image generation is billed separately against GitHub AI credits.

## Build and test

```bash
go test -race ./...
go vet ./...
go run ./cmd/build -test-mac       # isolated native window and lifecycle checks
go run ./cmd/build -target darwin  # dist/Bifrost-macOS.zip
go run ./cmd/build -target windows # dist/Bifrost.exe
```

The macOS package targets Apple Silicon and includes one Go core and one Cocoa launcher.
ZIP download size and extracted `.app` size are separate measurements; build
provenance records both.

Go 1.26+ is required; Cocoa builds also require macOS and Xcode Command Line Tools.
Builds run from a disposable local copy outside the checkout and OneDrive. Only
the completed installer and `SHA256SUMS.txt` return to `dist`; failed builds leave
the previous artifacts in place. macOS packaging verifies executable modes,
architectures, and the completed bundle signature. Windows cross-builds verify the
x64 GUI executable structure, while Windows-native builds also run the packaged
self-test.

Do not stop a running Bifröst instance to build or test it. `go run ./cmd/build -test-mac`
uses an isolated test app and does not bind the live bridge ports.

For headless development, use `go run ./cmd/bifrost --no-open --home <temporary-home>
--port-offset 10000`. All six loopback ports are offset. `--grok-only` serves the standalone Grok gateway using the
desktop-owned session; `--grok-prepare` prepares the managed desktop profile.
`--image-mcp` is the bundled stdio image tool and does not launch the app.
`--licenses` prints the bundled third-party notices without starting services.

To check an official Antigravity CLI against the isolated native gateway fixture,
set `BIFROST_ANTIGRAVITY_BIN` to that executable and run
`go test ./internal/bridge -run TestAntigravityNativeGatewayContract -count=1 -v`.
It uses synthetic credentials, a temporary home/workspace and mock Copilot replies;
its file permissions cover only two temporary read fixtures.

The retained JavaScript code under `legacy/` and fixture-generating scripts are development-only
behavior references. They are not included in native packages. Native source,
package checks, and actual Windows UI validation are reported separately.

## License

MIT
