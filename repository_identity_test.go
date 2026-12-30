package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRepositoryIdentityMatchesModuleAndREADME(t *testing.T) {
	const wantModule = "github.com/LiamDGray/devproxy"

	goMod, err := os.ReadFile(filepath.Join(".", "go.mod"))
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	lines := strings.Split(string(goMod), "\n")
	if len(lines) == 0 || !strings.HasPrefix(lines[0], "module ") {
		t.Fatalf("go.mod does not start with a module directive: %q", string(goMod))
	}
	if got := strings.TrimSpace(strings.TrimPrefix(lines[0], "module ")); got != wantModule {
		t.Errorf("go.mod module = %q, want %q", got, wantModule)
	}

	readme, err := os.ReadFile(filepath.Join(".", "README.md"))
	if err != nil {
		t.Fatalf("read README.md: %v", err)
	}
	readmeText := string(readme)
	if !strings.Contains(readmeText, fmt.Sprintf("go install %s@latest", wantModule)) {
		t.Errorf("README.md must document: go install %s@latest", wantModule)
	}
	if !strings.Contains(readmeText, "https://github.com/LiamDGray/devproxy/releases") {
		t.Errorf("README.md must link to the releases page at https://github.com/LiamDGray/devproxy/releases")
	}
	if strings.Contains(readmeText, "github.com/liamg/devproxy") {
		t.Errorf("README.md still references stale repository github.com/liamg/devproxy")
	}

	workflows, err := filepath.Glob(filepath.Join(".github", "workflows", "*.yml"))
	if err != nil {
		t.Fatalf("glob workflows: %v", err)
	}
	for _, path := range workflows {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		if strings.Contains(string(data), "github.com/liamg/devproxy") {
			t.Errorf("%s still references stale repository github.com/liamg/devproxy", path)
		}
	}
}
