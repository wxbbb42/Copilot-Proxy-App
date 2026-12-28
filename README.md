# Bifröst

<img src="assets/bifrost.png" alt="A star above the three paths of Bifröst" width="92">

In Norse mythology, Bifröst is the rainbow bridge between Midgard and Asgard.
This desktop app bridges your local AI clients and the models available through
your GitHub Copilot account. It runs natively on Apple Silicon macOS and Windows x64.

## Stable downloads · Bifröst 3.6.0

Bifröst continues [Kobashi](https://github.com/xjin6/kobashi) in this fork.
See the [release notes](docs/releases/3.6.0.md), [upgrade compatibility](docs/BRANDING.md), [architecture guide](docs/ARCHITECTURE.md)
and [build instructions](#build-and-test).

| Platform | Download | Installation |
| --- | --- | --- |
| Apple Silicon, macOS 12+ | [Bifrost-macOS.zip](https://github.com/wxbbb42/Copilot-Proxy-App/releases/download/v3.6.0/Bifrost-macOS.zip) | Extract outside the checkout and move `Bifröst.app` to Applications. |
| Windows 10/11 x64 | [Bifrost.exe](https://github.com/wxbbb42/Copilot-Proxy-App/releases/download/v3.6.0/Bifrost.exe) | Run the standalone executable. |

[SHA-256 checksums](https://github.com/wxbbb42/Copilot-Proxy-App/releases/download/v3.6.0/SHA256SUMS.txt)

**Upgrading from Kobashi** — Quit the previous app normally before opening Bifröst.
Both names share settings, client profiles, startup registration and local ports.
Keep `~/.kobashi` in place. If Start at login still points to the old installation,
turn it off and back on in Bifröst after moving the app.
WorkBuddy support ended in 3.6.0. Quit your previous bridge normally before upgrading so it can restore the models it managed.

### macOS first launch

If macOS blocks Bifröst because Apple could not verify it, first confirm that
you downloaded the ZIP from this repository and that its SHA-256 matches the
[release checksums](https://github.com/wxbbb42/Copilot-Proxy-App/releases/download/v3.6.0/SHA256SUMS.txt).
If the checksum differs, stop and download a fresh copy.

Once you trust the download and have moved `Bifröst.app` to Applications,
run this command once in Terminal, then open Bifröst again.

```bash
xattr -dr com.apple.quarantine "/Applications/Bifröst.app"
```

If Terminal reports `Permission denied` and you administer this Mac, retry with administrator privileges.

```bash
sudo xattr -dr com.apple.quarantine "/Applications/Bifröst.app"
```

This removes the download quarantine flag from this app only. It does not
notarize the app with Apple.

## Quick start

1. Open Bifröst and connect your GitHub account.
2. Enable the bridges you want to use.
3. Click the Claude, Codex, Grok or Antigravity icon to open the corresponding desktop app.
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

Bifröst never restarts a client. A catalog update cannot enable models outside your account or organization policy.

## Codex image history

Bifröst first tries to shrink large inline PNG and JPEG images in the outbound Responses request. It preserves the saved Codex transcript and never downloads a remote image for compaction.

- Up to 24 MiB and 48 images, this step forwards the original bytes. Above 24 MiB, it first tries full-resolution recompression on older images. Above 28 MiB it can also reduce resolution. A count over 48 requires removing image slots regardless of size.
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

Enable Antigravity and click its icon in Bifröst. The default desktop launch
opens a separate Google sign-in profile on both macOS and Windows. Sign in
there if prompted. Choose a Gemini model marked **· Copilot** to use the
connected GitHub Copilot account. Native Google choices still use your Google
plan. A Google quota error never switches providers automatically.

- Only the managed child receives the local Cloud Code and Gemini endpoint
  settings. Google Cloud Code requests pass through Bifröst to Google over
  HTTPS. The bridge adds compatible Copilot choices to the returned picker.
  Google login, Remote Control, Voice and Marketplace remain subject to
  Google's account eligibility, client version and administrator policy.
  A Copilot subscription cannot enable them. Remote Control with a custom
  model has not been verified.
- The separate Gemini adapter accepts a local key and uses the existing
  tool, image, reasoning and search conversions. Google credentials are
  never used for Copilot inference. Keep Bifröst running while using this
  profile. Reopen the managed window after an endpoint or model change.
- The new profile lives in `~/.kobashi/antigravity-google`. Existing personal
  and Enterprise Gateway profiles and conversations stay in place. This
  release does not edit the default Antigravity profile or OS-wide variables.
- To keep the previous Enterprise Gateway workflow, save
  `{"wireProtocol":"genai"}` or `{"wireProtocol":"openai"}` in
  `~/.kobashi/antigravity-wire.json` before starting Bifröst. This selects
  the existing `~/.kobashi/antigravity-profile` directory. Move that preference
  aside to return to Google sign-in mode. Standalone headless runs continue
  to use the Enterprise Gateway contract.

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
- Claude Code, OpenAI Codex, Grok Build or Antigravity for the corresponding bridge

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
