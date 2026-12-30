package main

import (
	"fmt"
	"os"
	"path/filepath"
)

// configDir returns the DevProxy configuration directory. It honors
// XDG_CONFIG_HOME when it is an absolute path and otherwise falls back to
// ~/.config/devproxy, matching the documented default config location.
func configDir() (string, error) {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(xdg) {
		return filepath.Join(xdg, "devproxy"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("failed to determine user home directory: %w", err)
	}
	return filepath.Join(home, ".config", "devproxy"), nil
}
