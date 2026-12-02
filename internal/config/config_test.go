package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSetKeepsOtherSettings(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c", "config.toml")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte("projects = \"/x\"\nvaults = [\"/a\"]\n[pricing.m]\ninput = 1.5\n"), 0o644)
	if err := Set(p, "vaults", []string{"/a", "~/b"}); err != nil {
		t.Fatal(err)
	}
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	home, _ := os.UserHomeDir()
	if c.Projects != "/x" || c.Pricing["m"].Input != 1.5 || len(c.Vaults) != 2 || c.Vaults[1] != filepath.Join(home, "b") {
		t.Fatalf("got %+v", c)
	}
	if Contract(filepath.Join(home, "v")) != "~/v" || Contract("/opt/v") != "/opt/v" {
		t.Fatal("Contract")
	}
}
