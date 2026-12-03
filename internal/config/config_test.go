package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoad(t *testing.T) {
	t.Setenv("MODE", "")
	t.Setenv(ConfigPathEnv, "")
	cfg, err := Load()
	if err != nil || cfg.Mode != ModeLocal || cfg.Server.Port != DefaultPort {
		t.Fatal("unexpected default configuration")
	}

	path := filepath.Join(t.TempDir(), "startup.toml")
	if err := os.WriteFile(path, []byte("[server]\nport = 8090\n[mysql]\ndsn = 'ignored by override'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(ConfigPathEnv, path)
	t.Setenv(MySQLDSNEnv, "")
	cfg, err = Load()
	if err != nil || cfg.Server.Port != 8090 || cfg.MySQL.DSN != "" {
		t.Fatal("configuration file or environment override was ignored")
	}
}

func TestConfigurationErrors(t *testing.T) {
	t.Setenv(ConfigPathEnv, "")
	t.Setenv("MODE", "cloud")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "unsupported in this build") {
		t.Fatal("cloud mode was not rejected")
	}

	t.Setenv("MODE", "")
	dir := t.TempDir()
	path := filepath.Join(dir, "startup.toml")
	t.Setenv(ConfigPathEnv, path)
	_, err := Load()
	if err == nil || strings.Contains(err.Error(), dir) {
		t.Fatal("missing-file error was absent or disclosed a local path")
	}
	if err := os.WriteFile(path, []byte("[mysql]\nunknown = 'private fixture'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(); err == nil || strings.Contains(err.Error(), "private fixture") {
		t.Fatal("bad-field error was absent or disclosed configuration contents")
	}
	if err := os.WriteFile(path, []byte("[server]\nport = 65536\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "server.port") {
		t.Fatal("out-of-range port did not produce an actionable error")
	}
}
