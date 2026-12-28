package bridge

import (
	"bytes"
	configfile "github.com/wxbbb42/Copilot-Proxy-App/internal/config"
	"os"
	"path/filepath"
	"testing"
)

func TestRetiredOverlayOnlyRemovesProvenEntries(t *testing.T) {
	for _, conflict := range []bool{false, true} {
		a := testApp(t, nil)
		gateway := "http://127.0.0.1:18926/v1"
		j := workbuddyConfigJournal{Version: 3, Gateway: gateway, Routes: map[string]string{"old": "upstream"}, Targets: map[string]workbuddyTargetJournal{}}
		original := map[string][]byte{}
		for _, dir := range []string{".workbuddy", ".workbuddy-ai"} {
			path := filepath.Join(a.options.Home, dir, "models.json")
			entry := object{"id": "old", "url": gateway, "KOBASHI_WORKBUDDY_OWNER": "v1", "apiKey": object{"$wbEncrypted": 1, "envelope": "fixture"}}
			j.Targets[workbuddyTargetName(path)] = workbuddyTargetJournal{Path: path, Entries: map[string]string{"old": workbuddyEntryDigest(entry)}}
			if conflict && dir == ".workbuddy-ai" {
				entry["name"] = "edited"
			}
			doc := object{"models": []any{object{"id": "personal"}, entry}, "availableModels": []any{"personal", "old"}, "keep": true}
			if err := configfile.WriteJSON(path, doc); err != nil {
				t.Fatal(err)
			}
			original[path], _ = os.ReadFile(path)
		}
		if err := a.retireWorkBuddy(); err != nil {
			t.Fatal(err)
		}
		if err := configfile.WriteJSON(a.workbuddyJournalPath(), j); err != nil {
			t.Fatal(err)
		}
		if err := a.retireWorkBuddy(); (err != nil) != conflict {
			t.Fatal(err)
		}
		for p, old := range original {
			data, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			if conflict {
				if !bytes.Equal(data, old) {
					t.Fatal("conflict changed one edition")
				}
				continue
			}
			doc, err := readObject(bytes.NewReader(data), 1<<20)
			if err != nil || len(arr(doc["models"])) != 1 || obj(arr(doc["models"])[0])["id"] != "personal" || len(arr(doc["availableModels"])) != 1 || doc["keep"] != true {
				t.Fatal("unexpected overlay cleanup")
			}
		}
		if _, err := os.Stat(a.workbuddyJournalPath()); os.IsNotExist(err) == conflict {
			t.Fatal("wrong journal state")
		}
	}
}
