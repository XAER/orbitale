package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadYAMLWithEnvRefs(t *testing.T) {
	t.Setenv("PVE_TOKEN", "abcdefghijklmnopqrstu")
	p := filepath.Join(t.TempDir(), "orbitale.yaml")
	os.WriteFile(p, []byte("listen: \":9000\"\nagents:\n  - name: pve\n    token: ${env:PVE_TOKEN}\nretention:\n  raw: 24h\n"), 0o600)
	cfg, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Listen != ":9000" || len(cfg.Agents) != 1 || cfg.Agents[0].Token != "abcdefghijklmnopqrstu" {
		t.Fatalf("unexpected config %+v", cfg)
	}
	if cfg.Retention.Raw != 24*time.Hour || cfg.Retention.Minute != 30*24*time.Hour {
		t.Fatalf("retention %+v", cfg.Retention)
	}
}

func TestValidateRejectsWeakOrDuplicateTokens(t *testing.T) {
	c := Default()
	c.Agents = []Agent{{Name: "a", Token: "short"}}
	if c.Validate() == nil {
		t.Error("short token accepted")
	}
	c.Agents = []Agent{{Name: "a", Token: "0123456789abcdef"}, {Name: "b", Token: "0123456789abcdef"}}
	if c.Validate() == nil {
		t.Error("duplicate token accepted")
	}
}

func TestMissingFileUsesDefaults(t *testing.T) {
	cfg, err := Load(filepath.Join(t.TempDir(), "nope.yaml"))
	if err != nil || cfg.Listen != ":8080" {
		t.Fatalf("cfg=%+v err=%v", cfg, err)
	}
}
