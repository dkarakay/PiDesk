package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestScreensReplaceDefaults(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "config.toml")
	os.WriteFile(p, []byte("[[screens]]\nname = \"calendar\"\nseconds = 30\n"), 0o644)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Screens) != 1 || c.Screens[0].Name != "calendar" || c.Screens[0].Seconds != 30 {
		t.Fatalf("screens = %+v", c.Screens)
	}
}

func TestSecrets(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "secrets.toml")
	os.WriteFile(p, []byte("[[calendars]]\nurl = \"https://example.com/a.ics\"\n"), 0o600)
	c := Default()
	if err := c.LoadSecrets(p); err != nil {
		t.Fatal(err)
	}
	if len(c.Secrets.Calendars) != 1 || c.Secrets.Calendars[0].Name != "Calendar 1" {
		t.Fatalf("secrets = %+v", c.Secrets)
	}
	// A missing secrets file is fine.
	c2 := Default()
	if err := c2.LoadSecrets(filepath.Join(dir, "nope.toml")); err != nil {
		t.Fatal(err)
	}
}

func TestBadScreenName(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.toml")
	os.WriteFile(p, []byte("[[screens]]\nname = \"nope\"\nseconds = 30\n"), 0o644)
	if _, err := Load(p); err == nil {
		t.Fatal("expected error for unknown screen")
	}
}
