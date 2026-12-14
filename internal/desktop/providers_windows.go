package desktop

import "github.com/wxbbb42/Copilot-Proxy-App/internal/providers"

type providerRow struct {
	providers.Provider
	id, openID int
	artwork    string
}

var dashboardBridges = windowsRows()
var trayBridges = dashboardBridges

func windowsRows() []providerRow {
	ids := map[string][2]int{
		"claude":      {idClaude, idOpenClaude},
		"codex":       {idCodex, idOpenCodex},
		"grok":        {idGrok, idOpenGrok},
		"antigravity": {idAntigravity, idOpenAntigravity},
		"workbuddy":   {idWorkBuddy, idOpenWorkBuddy},
	}
	var rows []providerRow
	for _, p := range providers.All() {
		pair, ok := ids[p.ID]
		if !ok {
			panic("no native controls for " + p.ID)
		}
		artwork := p.Menu
		if artwork == p.ID {
			artwork = "menu-" + artwork
		}
		rows = append(rows, providerRow{Provider: p, id: pair[0], openID: pair[1], artwork: artwork})
	}
	return rows
}
func launcherID(path string) int {
	for _, p := range dashboardBridges {
		if p.Open() == path {
			return p.openID
		}
	}
	return 0
}
