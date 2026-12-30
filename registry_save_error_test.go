package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAllocateReturnsSaveErrorForExistingRoute(t *testing.T) {
	reg, err := NewRegistry(filepath.Join(t.TempDir(), "routes.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reg.Allocate("app", "first", "/health"); err != nil {
		t.Fatal(err)
	}

	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("not a directory"), 0600); err != nil {
		t.Fatal(err)
	}
	reg.filePath = filepath.Join(blocker, "routes.json")

	if _, err := reg.Allocate("app", "second", "/health"); err == nil {
		t.Fatal("expected Allocate to return the save error for an existing route")
	}
	if entry, found := reg.routes["app"]; !found || entry.Description != "first" {
		t.Fatalf("in-memory route changed despite save failure: %+v (found=%v)", entry, found)
	}
}

func TestAllocateRevertsNewRouteWhenSaveFails(t *testing.T) {
	reg, err := NewRegistry(filepath.Join(t.TempDir(), "routes.json"))
	if err != nil {
		t.Fatal(err)
	}

	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("not a directory"), 0600); err != nil {
		t.Fatal(err)
	}
	reg.filePath = filepath.Join(blocker, "routes.json")

	if _, err := reg.Allocate("new-app", "desc", "/health"); err == nil {
		t.Fatal("expected Allocate to return a save error")
	}
	if _, found := reg.routes["new-app"]; found {
		t.Fatal("failed allocation left a route in memory")
	}
}
