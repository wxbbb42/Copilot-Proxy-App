// Package brand defines the product and package names used by the native builds.
package brand

import "os"

const (
	Name         = "Bifröst"
	MacApp       = Name + ".app"
	MacArchive   = "Bifrost-macOS.zip"
	WindowsEXE   = "Bifrost.exe"
	Launcher     = "bifrost"
	CoreARM64    = "bifrost-arm64"
	LogFile      = "bifrost.log"
	NativeHeader = "X-Bifrost-Native"
)

// These IDs are external contracts. Changing them would split installed
// state, startup registration or single-instance detection across upgrades.
const (
	BundleID           = "com.xjin6.kobashi"
	StateDirectory     = ".kobashi"
	StartupValue       = "Kobashi"
	LegacyWindowClass  = "KobashiNativeWindow"
	LegacyNativeHeader = "X-Kobashi-Native"
)

// Env gives explicit BIFROST_ overrides precedence, even if deliberately empty.
func Env(key string) string {
	if value, ok := os.LookupEnv("BIFROST_" + key); ok {
		return value
	}
	return os.Getenv("KOBASHI_" + key)
}
