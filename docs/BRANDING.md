# Bifröst naming and upgrade compatibility

The visible name is **Bifröst**. Artifact names use ASCII so download URLs and command lines work consistently across platforms. The Go constants live in [internal/brand](../internal/brand). See [AGENTS.md](../AGENTS.md) for packaging and upgrade conventions.

| Surface | Current name |
| --- | --- |
| macOS archive and bundle | `Bifrost-macOS.zip` and `Bifröst.app` |
| Cocoa launcher and Apple Silicon core | `Contents/MacOS/bifrost` and `Contents/Resources/bin/bifrost-arm64` |
| Windows executable | `Bifrost.exe` |
| Package metadata | `BifrostCore`, `BifrostVersion`, `BifrostBuildDate`, `BifrostArchitectures` |
| Log and generated image filenames | `bifrost.log` and `bifrost-image-…` |
| Build workspace override | `BIFROST_BUILD_TMPDIR` |

The build checks macOS metadata after extracting the ZIP. Windows packaging checks product metadata, the original filename and the manifest. The host-native self-test reports the product and version. Release-name tests cover the published installer names and workflow.

## Why some historical names remain

| Identifier | Compatibility reason |
| --- | --- |
| `com.xjin6.kobashi` | Keeps macOS bundle identity, LaunchAgent registration and Windows assembly identity stable. |
| `~/.kobashi` | Existing sessions, settings, generated images, managed profiles and ownership journals stay together. No data is copied or moved. |
| Windows Run value, earlier native window class and control header | Older installations retain startup and single-instance behavior. Current builds use a Bifröst window class and advertise both header names. |
| `model_providers.kobashi`, `kobashi_image`, ownership fields and legacy comments | Existing clients and configuration restoration depend on exact identifiers. Current comments use the new name. |
| Provider IDs, historical model aliases, tool names and replay envelopes | Existing conversations and managed profiles must keep resolving across upgrades. |
| `KOBASHI_*` overrides | Existing launcher, build and test overrides remain readable. An explicitly supplied `BIFROST_*` equivalent wins, including an empty value. Client-specific ownership fields are separate from overrides. |

The [legacy implementation](../legacy/README.md), its fixtures, historical HTML reference, attribution and [published release notes](releases/) keep their original names. New releases use the current naming scheme. Historical screenshots and signatures describe the binaries that were actually shipped.
