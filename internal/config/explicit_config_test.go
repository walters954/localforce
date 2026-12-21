package config

import (
	"os"
	"path/filepath"
	"testing"
)

// LOCALFORCE_CONFIG applies a configuration file kept outside the project
// root, so a checkout that must stay read-only can still declare org shape.
func TestExplicitConfigOverridesNearestSearch(t *testing.T) {
	projectRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(projectRoot, "glade.yml"), []byte("org:\n  features: [PersonAccounts]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	external := filepath.Join(t.TempDir(), "outside.yml")
	if err := os.WriteFile(external, []byte("org:\n  features: [StateAndCountryPicklist, AccountTeams]\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, path, err := LoadNearest(projectRoot)
	if err != nil || len(cfg.Org.Features) != 1 || cfg.Org.Features[0] != "PersonAccounts" {
		t.Fatalf("without the override: cfg=%+v path=%q err=%v", cfg.Org, path, err)
	}

	t.Setenv(ExplicitConfigEnvVar, external)
	cfg, path, err = LoadNearest(projectRoot)
	if err != nil {
		t.Fatal(err)
	}
	if path != external {
		t.Fatalf("path = %q, want %q", path, external)
	}
	if len(cfg.Org.Features) != 2 || cfg.Org.Features[0] != "StateAndCountryPicklist" || cfg.Org.Features[1] != "AccountTeams" {
		t.Fatalf("features = %v", cfg.Org.Features)
	}
}

func TestExplicitPathIsAbsolute(t *testing.T) {
	t.Setenv(ExplicitConfigEnvVar, "relative.yml")
	if got := ExplicitPath(); !filepath.IsAbs(got) {
		t.Fatalf("ExplicitPath() = %q, want an absolute path", got)
	}
	t.Setenv(ExplicitConfigEnvVar, "  ")
	if got := ExplicitPath(); got != "" {
		t.Fatalf("ExplicitPath() = %q for a blank value, want empty", got)
	}
}
