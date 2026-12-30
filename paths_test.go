package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfigDirHonorsXDGConfigHome(t *testing.T) {
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)

	got, err := configDir()
	if err != nil {
		t.Fatalf("configDir: %v", err)
	}
	want := filepath.Join(xdg, "devproxy")
	if got != want {
		t.Fatalf("configDir() = %q, want %q", got, want)
	}
}

func TestConfigDirFallsBackToHomeConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	got, err := configDir()
	if err != nil {
		t.Fatalf("configDir: %v", err)
	}
	want := filepath.Join(home, ".config", "devproxy")
	if got != want {
		t.Fatalf("configDir() = %q, want %q", got, want)
	}
}

func TestNewRegistryUsesDefaultConfigPath(t *testing.T) {
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)

	reg, err := NewRegistry("")
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	want := filepath.Join(xdg, "devproxy", "routes.json")
	if reg.filePath != want {
		t.Fatalf("registry filePath = %q, want %q", reg.filePath, want)
	}
}

func TestNewLauncherUsesDefaultConfigDirs(t *testing.T) {
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)

	reg, err := NewRegistry(filepath.Join(t.TempDir(), "routes.json"))
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	launcher := NewLauncher(reg)

	wantLogs := filepath.Join(xdg, "devproxy", "logs")
	wantPIDs := filepath.Join(xdg, "devproxy", "pids")
	if launcher.logDir != wantLogs {
		t.Errorf("launcher logDir = %q, want %q", launcher.logDir, wantLogs)
	}
	if launcher.pidsDir != wantPIDs {
		t.Errorf("launcher pidsDir = %q, want %q", launcher.pidsDir, wantPIDs)
	}
	for _, dir := range []string{wantLogs, wantPIDs} {
		info, err := os.Stat(dir)
		if err != nil {
			t.Errorf("expected launcher to create %s: %v", dir, err)
		} else if !info.IsDir() {
			t.Errorf("%s is not a directory", dir)
		}
	}
}

func TestConfigDirIgnoresRelativeXDGConfigHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", "relative/config")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	got, err := configDir()
	if err != nil {
		t.Fatalf("configDir: %v", err)
	}
	want := filepath.Join(home, ".config", "devproxy")
	if got != want {
		t.Fatalf("configDir() = %q, want %q", got, want)
	}
}

func TestConfigDirErrorsWithoutHome(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")

	if _, err := configDir(); err == nil {
		t.Fatal("expected configDir to fail when no home directory is defined")
	}
}
