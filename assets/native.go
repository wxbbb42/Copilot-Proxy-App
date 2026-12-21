package assets

import _ "embed"

//go:embed bifrost.ico
var Icon []byte

//go:embed bifrost.png
var Artwork []byte

//go:embed github.png
var GitHub []byte

//go:embed claude.png
var Claude []byte

//go:embed codex.png
var Codex []byte

//go:embed codex-menu.png
var CodexMenu []byte

//go:embed grok.png
var Grok []byte

//go:embed antigravity.png
var Antigravity []byte

//go:embed workbuddy.png
var WorkBuddy []byte

//go:embed workbuddy-menu.png
var WorkBuddyMenu []byte

//go:embed third-party-notices.txt
var ThirdPartyNotices []byte

//go:embed native-messages.json
var NativeMessages []byte

// White alpha templates rasterized from the established ui.html SVG paths.
// The native renderers apply their own foreground tint without a SVG engine.
//
//go:embed theme-sun.png
var ThemeSun []byte

//go:embed theme-moon.png
var ThemeMoon []byte

//go:embed refresh-models.png
var RefreshModels []byte

//go:embed providers.json
var ProviderManifest []byte

//go:embed bifrost-template.png
var Mark []byte

//go:embed portal-dark.png
var PortalDark []byte

//go:embed portal-light.png
var PortalLight []byte

//go:embed bifrost-mask.png
var GlowMask []byte
