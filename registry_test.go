package main

import (
	"path/filepath"
	"testing"
)

func TestAllocateNewPort(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "routes.json")

	reg, err := NewRegistry(configPath)
	if err != nil {
		t.Fatalf("failed to create registry: %v", err)
	}

	entry1, err := reg.Allocate("my-app", "My Test App", "/health")
	if err != nil {
		t.Fatalf("failed to allocate port: %v", err)
	}

	if entry1.Port < 18000 || entry1.Port > 18999 {
		t.Errorf("allocated port %d outside expected range [18000, 18999]", entry1.Port)
	}
	if entry1.Name != "my-app" {
		t.Errorf("expected name 'my-app', got '%s'", entry1.Name)
	}

	// Idempotent allocation
	entry2, err := reg.Allocate("my-app", "", "")
	if err != nil {
		t.Fatalf("failed second allocation: %v", err)
	}
	if entry2.Port != entry1.Port {
		t.Errorf("expected idempotent port %d, got %d", entry1.Port, entry2.Port)
	}

	// Another app
	entry3, err := reg.Allocate("other-app", "", "")
	if err != nil {
		t.Fatalf("failed to allocate other-app: %v", err)
	}
	if entry3.Port == entry1.Port {
		t.Errorf("expected distinct port for other-app, got same port %d", entry3.Port)
	}

	// Verify persistence by reloading from disk
	reg2, err := NewRegistry(configPath)
	if err != nil {
		t.Fatalf("failed to reload registry: %v", err)
	}
	loaded, exists := reg2.Get("my-app")
	if !exists {
		t.Fatalf("expected my-app to exist after reload")
	}
	if loaded.Port != entry1.Port {
		t.Errorf("expected loaded port %d, got %d", entry1.Port, loaded.Port)
	}
}

func TestRegisterAndRemove(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "routes.json")

	reg, err := NewRegistry(configPath)
	if err != nil {
		t.Fatalf("failed to create registry: %v", err)
	}

	err = reg.Register("custom-app", 18080, "Perchance Studio", "/health")
	if err != nil {
		t.Fatalf("failed to register custom-app: %v", err)
	}

	entry, exists := reg.Get("custom-app")
	if !exists {
		t.Fatalf("expected custom-app to exist")
	}
	if entry.Port != 18080 {
		t.Errorf("expected port 18080, got %d", entry.Port)
	}
	if entry.Description != "Perchance Studio" {
		t.Errorf("expected description 'Perchance Studio', got '%s'", entry.Description)
	}

	// Remove
	err = reg.Remove("custom-app")
	if err != nil {
		t.Fatalf("failed to remove custom-app: %v", err)
	}
	_, exists = reg.Get("custom-app")
	if exists {
		t.Errorf("expected custom-app to be removed")
	}
}

func TestExternalFileModificationReload(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "routes.json")

	reg1, err := NewRegistry(configPath)
	if err != nil {
		t.Fatalf("failed to create reg1: %v", err)
	}

	reg2, err := NewRegistry(configPath)
	if err != nil {
		t.Fatalf("failed to create reg2: %v", err)
	}

	// reg2 adds a new route
	err = reg2.Register("synced-app", 18055, "Auto-sync test", "/health")
	if err != nil {
		t.Fatalf("failed to register in reg2: %v", err)
	}

	// reg1 should see it via auto-reload
	entry, exists := reg1.Get("synced-app")
	if !exists {
		t.Fatalf("expected reg1 to see synced-app via reload")
	}
	if entry.Port != 18055 {
		t.Errorf("expected port 18055, got %d", entry.Port)
	}

	list := reg1.List()
	found := false
	for _, it := range list {
		if it.Name == "synced-app" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("expected reg1.List() to contain synced-app")
	}
}

func TestUpsertWithLaunchConfig(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "routes.json")

	reg, err := NewRegistry(configPath)
	if err != nil {
		t.Fatalf("failed to create registry: %v", err)
	}

	err = reg.Upsert(RouteEntry{
		Name:        "sillytavern",
		Port:        18012,
		Description: "SillyTavern LLM UI",
		HealthPath:  "/",
		LaunchCmd:   "node server.js",
		LaunchDir:   "/home/liam/src/SillyTavern",
		StopCmd:     "pkill -f 'node server.js'",
	})
	if err != nil {
		t.Fatalf("failed to upsert route: %v", err)
	}

	entry, found := reg.Get("sillytavern")
	if !found {
		t.Fatalf("expected sillytavern to exist")
	}
	if entry.LaunchCmd != "node server.js" {
		t.Errorf("expected LaunchCmd 'node server.js', got %q", entry.LaunchCmd)
	}
	if entry.LaunchDir != "/home/liam/src/SillyTavern" {
		t.Errorf("expected LaunchDir '/home/liam/src/SillyTavern', got %q", entry.LaunchDir)
	}
	if entry.StopCmd != "pkill -f 'node server.js'" {
		t.Errorf("expected StopCmd 'pkill -f 'node server.js'', got %q", entry.StopCmd)
	}

	// Reload from file to verify JSON serialization
	reg2, err := NewRegistry(configPath)
	if err != nil {
		t.Fatalf("failed to reload registry: %v", err)
	}
	loaded, found := reg2.Get("sillytavern")
	if !found {
		t.Fatalf("expected sillytavern after reload")
	}
	if loaded.LaunchCmd != "node server.js" || loaded.LaunchDir != "/home/liam/src/SillyTavern" {
		t.Errorf("loaded entry mismatch: %+v", loaded)
	}
}


