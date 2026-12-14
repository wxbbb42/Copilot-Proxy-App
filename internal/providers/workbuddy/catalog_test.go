package workbuddy

import "testing"

func TestRenamePreservesConversationIDs(t *testing.T) {
	models := []Model{{ID: "gpt-test", Name: "Test"}}
	old := "Test · Kobashi"
	fresh, err := AssignWorkBuddyClientIDs(models, nil)
	if err != nil || fresh[0].ClientID != "Test · Bifröst" {
		t.Fatal(fresh, err)
	}
	if route := ResolveWorkBuddyModel(fresh, old); route == nil || route.ID != "gpt-test" || route.ClientID != old {
		t.Fatal(route)
	}
	if ResolveWorkBuddyModel(fresh, "Other · Kobashi") != nil {
		t.Fatal("unknown alias accepted")
	}
	saved, err := AssignWorkBuddyClientIDs(models, map[string]string{old: "gpt-test"})
	if err != nil || saved[0].ClientID != old {
		t.Fatal(saved, err)
	}
}
