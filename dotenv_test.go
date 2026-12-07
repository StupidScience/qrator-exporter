package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadDotEnvFile(t *testing.T) {
	key := "QRATOR_EXPORTER_DOTENV_TEST"
	previous, wasSet := os.LookupEnv(key)
	t.Cleanup(func() {
		if wasSet {
			_ = os.Setenv(key, previous)
			return
		}
		_ = os.Unsetenv(key)
	})
	_ = os.Unsetenv(key)

	path := filepath.Join(t.TempDir(), ".env")
	contents := "# comment\nexport " + key + `="token with spaces"` + "\n"
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatalf("write dotenv file: %v", err)
	}
	if err := loadDotEnvFile(path); err != nil {
		t.Fatalf("load dotenv file: %v", err)
	}
	if got := os.Getenv(key); got != "token with spaces" {
		t.Fatalf("dotenv value = %q, want %q", got, "token with spaces")
	}
}

func TestDotEnvDoesNotOverrideEnvironment(t *testing.T) {
	key := "QRATOR_EXPORTER_DOTENV_PRECEDENCE_TEST"
	previous, wasSet := os.LookupEnv(key)
	t.Cleanup(func() {
		if wasSet {
			_ = os.Setenv(key, previous)
			return
		}
		_ = os.Unsetenv(key)
	})
	if err := os.Setenv(key, "process-value"); err != nil {
		t.Fatalf("set environment: %v", err)
	}

	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte(key+"=file-value\n"), 0600); err != nil {
		t.Fatalf("write dotenv file: %v", err)
	}
	if err := loadDotEnvFile(path); err != nil {
		t.Fatalf("load dotenv file: %v", err)
	}
	if got := os.Getenv(key); got != "process-value" {
		t.Fatalf("dotenv overwrote process environment with %q", got)
	}
}

func TestDotEnvRejectsInvalidLine(t *testing.T) {
	if err := parseDotEnvLine("not-an-assignment"); err == nil {
		t.Fatal("expected invalid dotenv line error")
	}
}
