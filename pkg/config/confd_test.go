package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeConfD is a small helper to drop a fragment into <dir>/conf.d/<name>.
func writeConfD(t *testing.T, dir, name, body string) {
	t.Helper()
	cd := filepath.Join(dir, "conf.d")
	if err := os.MkdirAll(cd, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cd, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestLoad_ConfD_FragmentOverridesScalar_PreservesUnrelated is the critical
// merge-not-zero check: a fragment that sets only SOME sub-keys of a [section]
// overrides those and leaves the rest of the section (and other sections)
// untouched. If BurntSushi zeroed unspecified fields on a second decode this
// test would fail, forcing a map-level deep merge instead.
func TestLoad_ConfD_FragmentOverridesScalar_PreservesUnrelated(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "")

	tmp := t.TempDir()
	path := filepath.Join(tmp, "config.toml")
	if err := os.WriteFile(path, []byte(`
[github]
token = "ghp_base"
owner = "baseorg"

[log]
level = "debug"
format = "json"
`), 0o644); err != nil {
		t.Fatal(err)
	}

	// Fragment sets ONLY log.level, leaving log.format and the whole [github]
	// section to be preserved from the base file.
	writeConfD(t, tmp, "50-log.toml", `
[log]
level = "warn"
`)

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if cfg.Log.Level != "warn" {
		t.Errorf("Log.Level = %q, want %q (fragment should override)", cfg.Log.Level, "warn")
	}
	if cfg.Log.Format != "json" {
		t.Errorf("Log.Format = %q, want %q (base sub-key must be preserved, not zeroed)", cfg.Log.Format, "json")
	}
	if cfg.GitHub.Owner != "baseorg" {
		t.Errorf("GitHub.Owner = %q, want %q (unrelated base section must survive)", cfg.GitHub.Owner, "baseorg")
	}
	if cfg.GitHub.Token != "ghp_base" {
		t.Errorf("GitHub.Token = %q, want %q", cfg.GitHub.Token, "ghp_base")
	}
}

// TestLoad_ConfD_SortedPrecedence verifies fragments are applied in lexical
// filename order, so the later (higher-numbered) file wins.
func TestLoad_ConfD_SortedPrecedence(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "")

	tmp := t.TempDir()
	path := filepath.Join(tmp, "config.toml")
	if err := os.WriteFile(path, []byte(`
[github]
token = "ghp_base"
owner = "baseorg"

[log]
level = "info"
`), 0o644); err != nil {
		t.Fatal(err)
	}

	// Intentionally create the higher-numbered file first to prove ordering is
	// by name, not by directory/creation order.
	writeConfD(t, tmp, "20-override.toml", `
[log]
level = "error"
`)
	writeConfD(t, tmp, "10-override.toml", `
[log]
level = "warn"
`)

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if cfg.Log.Level != "error" {
		t.Errorf("Log.Level = %q, want %q (20- fragment should win over 10-)", cfg.Log.Level, "error")
	}
}

// TestLoad_ConfD_AbsentDir confirms that with no conf.d directory the result is
// identical to loading the base file alone, with no error.
func TestLoad_ConfD_AbsentDir(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "")

	tmp := t.TempDir()
	path := filepath.Join(tmp, "config.toml")
	if err := os.WriteFile(path, []byte(`
[github]
token = "ghp_base"
owner = "baseorg"

[log]
level = "debug"
`), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.Log.Level != "debug" {
		t.Errorf("Log.Level = %q, want %q", cfg.Log.Level, "debug")
	}
	if cfg.GitHub.Owner != "baseorg" {
		t.Errorf("GitHub.Owner = %q, want %q", cfg.GitHub.Owner, "baseorg")
	}
}

// TestLoad_ConfD_EmptyDirIgnoresNonToml confirms a present-but-empty conf.d, and
// one holding only non-.toml files / dotfiles / subdirectories, is a no-op.
func TestLoad_ConfD_EmptyDirIgnoresNonToml(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "")

	tmp := t.TempDir()
	path := filepath.Join(tmp, "config.toml")
	if err := os.WriteFile(path, []byte(`
[github]
token = "ghp_base"
owner = "baseorg"

[log]
level = "debug"
`), 0o644); err != nil {
		t.Fatal(err)
	}

	// A .toml dotfile (skipped), a non-toml file (skipped), and a subdirectory
	// named like a fragment (skipped) must all be ignored. The dotfile and the
	// dir would break parsing if they were not skipped.
	writeConfD(t, tmp, ".hidden.toml", `level = "this would be invalid as top-level"`)
	writeConfD(t, tmp, "notes.txt", `not toml at all !!!`)
	if err := os.MkdirAll(filepath.Join(tmp, "conf.d", "sub.toml"), 0o755); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.Log.Level != "debug" {
		t.Errorf("Log.Level = %q, want %q (non-.toml/dotfile/dir must be ignored)", cfg.Log.Level, "debug")
	}
}

// TestLoad_ConfD_MalformedFragment confirms a fragment that fails to parse
// returns an error naming the offending file.
func TestLoad_ConfD_MalformedFragment(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "")

	tmp := t.TempDir()
	path := filepath.Join(tmp, "config.toml")
	if err := os.WriteFile(path, []byte(`
[github]
token = "ghp_base"
owner = "baseorg"
`), 0o644); err != nil {
		t.Fatal(err)
	}

	writeConfD(t, tmp, "99-broken.toml", `[log`) // unterminated table header

	_, err := Load(path)
	if err == nil {
		t.Fatal("Load() error = nil, want error for malformed fragment")
	}
	if !strings.Contains(err.Error(), "99-broken.toml") {
		t.Errorf("error %q does not name the offending fragment %q", err.Error(), "99-broken.toml")
	}
}
