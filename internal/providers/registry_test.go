package providers

import "testing"

func TestNativeContract(t *testing.T) {
	want := []string{"claude", "codex", "grok", "antigravity", "workbuddy"}
	entries := All()
	if len(entries) != len(want) {
		t.Fatal(entries)
	}
	fields := map[string]bool{}
	for i, p := range entries {
		if p.ID != want[i] || p.Name == "" || p.Menu == "" || p.Support == "" || fields[p.Support] {
			t.Fatalf("invalid provider %d: %+v", i, p)
		}
		fields[p.Support] = true
		for _, path := range []string{p.Open(), p.Toggle()} {
			if got, ok := ForAction(path); !ok || got != p {
				t.Error(path, got)
			}
			if _, ok := ForAction(path + "/"); ok {
				t.Error("accepted a partial match", path)
			}
		}
	}
	entries[0].ID = "changed"
	if All()[0].ID != want[0] {
		t.Fatal("caller modified shared registry")
	}
}
