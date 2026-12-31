package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDocsDocumentNativePlatformAlternatives(t *testing.T) {
	readme, err := os.ReadFile(filepath.Join(".", "README.md"))
	if err != nil {
		t.Fatalf("read README.md: %v", err)
	}
	readmeText := string(readme)
	if strings.Contains(strings.ToLower(readmeText), "native unix") {
		t.Error("README.md should not describe Linux-only tooling as a native Unix alternative")
	}
	if strings.Count(readmeText, "docs/NATIVE.md") < 2 {
		t.Error("README.md should link docs/NATIVE.md from more than one section")
	}

	native, err := os.ReadFile(filepath.Join(".", "docs", "NATIVE.md"))
	if err != nil {
		t.Fatalf("read docs/NATIVE.md: %v", err)
	}
	nativeText := string(native)
	for _, want := range []string{
		"## Linux",
		"## macOS",
		"## BSDs",
		"## Windows",
		"systemd-socket-proxyd --exit-idle-time",
		"StopWhenUnneeded=yes",
		"systemctl --user",
		"journalctl --user",
		"launchd",
		"launchctl bootstrap",
		"rcctl",
		"IIS",
		"New-Service",
		"pandoc",
		"mdcat",
	} {
		if !strings.Contains(nativeText, want) {
			t.Errorf("docs/NATIVE.md does not document %q", want)
		}
	}
}

func TestREADMEDocsIndexLinksMovedGuides(t *testing.T) {
	readme, err := os.ReadFile(filepath.Join(".", "README.md"))
	if err != nil {
		t.Fatalf("read README.md: %v", err)
	}
	text := string(readme)
	guides := []struct {
		path    string
		heading string
	}{
		{"docs/CLI.md", "# CLI Reference"},
		{"docs/NETWORKING.md", "# Networking, Tailscale, and Caddy"},
		{"docs/OPERATIONS.md", "# Operations"},
		{"docs/AGENT_INTEGRATION.md", "# Agent Integration"},
	}
	for _, guide := range guides {
		if !strings.Contains(text, "("+guide.path+")") {
			t.Errorf("README.md does not link %s", guide.path)
		}
		content, err := os.ReadFile(filepath.Join(".", filepath.FromSlash(guide.path)))
		if err != nil {
			t.Fatalf("read %s: %v", guide.path, err)
		}
		if !strings.Contains(string(content), guide.heading) {
			t.Errorf("%s does not start with %q", guide.path, guide.heading)
		}
	}
	if strings.Contains(text, "## CLI Reference") {
		t.Error("README.md still embeds the full CLI reference")
	}
	if strings.Contains(text, "## Systemd Service (Linux User Service)") {
		t.Error("README.md still embeds the full systemd service guide")
	}
}

func TestAgentSkillIsDocumented(t *testing.T) {
	skillPath := filepath.Join(".", "skills", "devproxy", "SKILL.md")
	skill, err := os.ReadFile(skillPath)
	if err != nil {
		t.Fatalf("read %s: %v", skillPath, err)
	}
	skillText := strings.ReplaceAll(string(skill), "\r\n", "\n")
	if !strings.HasPrefix(skillText, "---\nname: devproxy\ndescription:") {
		t.Errorf("%s does not start with the devproxy skill frontmatter", skillPath)
	}
	for _, want := range []string{"devproxy alloc", "devproxy serve", "devproxy register"} {
		if !strings.Contains(skillText, want) {
			t.Errorf("%s does not document %q", skillPath, want)
		}
	}
	readme, err := os.ReadFile(filepath.Join(".", "README.md"))
	if err != nil {
		t.Fatalf("read README.md: %v", err)
	}
	if !strings.Contains(string(readme), "skills/devproxy/SKILL.md") {
		t.Error("README.md must link to skills/devproxy/SKILL.md")
	}
}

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
