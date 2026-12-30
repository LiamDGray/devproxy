package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAllocOptionsReturnPersistenceErrors(t *testing.T) {
	reg, err := NewRegistry(filepath.Join(t.TempDir(), "routes.json"))
	if err != nil {
		t.Fatal(err)
	}
	entry, err := reg.Allocate("demo-app", "", "")
	if err != nil {
		t.Fatal(err)
	}
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("not a directory"), 0600); err != nil {
		t.Fatal(err)
	}
	reg.filePath = filepath.Join(blocker, "routes.json")

	_, err = applyAllocOptions(reg, entry, allocOptions{launchCmd: "echo hi", launchDir: t.TempDir()})
	if err == nil {
		t.Fatal("expected alloc option persistence to return the Upsert error")
	}
}
