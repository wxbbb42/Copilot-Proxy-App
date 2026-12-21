package bridge

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/wxbbb42/Copilot-Proxy-App/internal/copilot"
)

const releasesPage = "https://github.com/wxbbb42/Copilot-Proxy-App/releases/"

var stableTag = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

func newerRelease(local, tag string) (bool, error) {
	core, _, _ := strings.Cut(local, "+")
	core, _, pre := strings.Cut(core, "-")
	if !stableTag.MatchString(tag) || !stableTag.MatchString("v"+core) {
		return false, errors.New("Unrecognized version.")
	}
	current, latest := strings.Split(core, "."), strings.Split(tag[1:], ".")
	for i := range current {
		a, e1 := strconv.ParseUint(current[i], 10, 32)
		b, e2 := strconv.ParseUint(latest[i], 10, 32)
		if e1 != nil || e2 != nil {
			return false, errors.New("Invalid version.")
		}
		if b != a {
			return b > a, nil
		}
	}
	return pre, nil
}

// Only public release metadata. No Copilot headers, account identifiers,
// downloaded binaries, automatic installs or restarts.
func (a *App) checkUpdates(parent context.Context) (object, error) {
	ctx, cancel := context.WithTimeout(parent, 8*time.Second)
	defer cancel()
	// GitHub sends /latest to the latest published release. Check only the
	// redirect destination without following it or downloading any asset.
	res, err := copilot.Do(a.client, ctx, http.MethodHead, releasesPage+"latest", nil, http.Header{"User-Agent": {"Bifrost-Update-Check"}})
	if err != nil {
		return nil, errors.New("Could not reach GitHub. Check your network and try again.")
	}
	defer res.Body.Close()
	if res.StatusCode == 403 || res.StatusCode == 429 {
		return nil, errors.New("GitHub limited update checks. Try again later.")
	}
	location, err := res.Location()
	if err != nil || res.StatusCode < 300 || res.StatusCode >= 400 {
		return nil, errors.New("Could not verify the latest stable GitHub release.")
	}
	tag, ok := strings.CutPrefix(location.String(), releasesPage+"tag/")
	if !ok || !stableTag.MatchString(tag) {
		return nil, errors.New("Unexpected release location.")
	}
	available, err := newerRelease(a.options.Version, tag)
	if err != nil {
		return nil, err
	}
	message := "Installed: " + a.options.Version + "\nLatest stable: " + tag[1:]
	if !available && strings.Contains(a.options.Version, "-") {
		message += "\nYou are running a development build."
	}
	return object{"available": available, "message": message}, nil
}
