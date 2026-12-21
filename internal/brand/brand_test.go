package brand

import (
	"os"
	"testing"
)

func TestEnvironmentCompatibility(t *testing.T) {
	t.Setenv("BIFROST_BRAND_TEST", "")
	os.Unsetenv("BIFROST_BRAND_TEST")
	t.Setenv("KOBASHI_BRAND_TEST", "previous")
	if got := Env("BRAND_TEST"); got != "previous" {
		t.Fatal(got)
	}
	t.Setenv("BIFROST_BRAND_TEST", "current")
	if got := Env("BRAND_TEST"); got != "current" {
		t.Fatal(got)
	}
	t.Setenv("BIFROST_BRAND_TEST", "")
	if got := Env("BRAND_TEST"); got != "" {
		t.Fatal("empty override fell through")
	}
}
