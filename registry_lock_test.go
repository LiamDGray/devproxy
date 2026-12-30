package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAllocateReloadsUnderCrossProcessLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "routes.json")
	reg1, err := NewRegistry(path)
	if err != nil {
		t.Fatal(err)
	}
	reg2, err := NewRegistry(path)
	if err != nil {
		t.Fatal(err)
	}

	entry1, err := reg1.Allocate("first-app", "", "")
	if err != nil {
		t.Fatal(err)
	}
	entry2, err := reg2.Allocate("second-app", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if entry1.Port == entry2.Port {
		t.Fatalf("two stale registry processes allocated the same port %d", entry1.Port)
	}

	reloaded, err := NewRegistry(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, found := reloaded.Get("first-app"); !found {
		t.Fatal("first-app was lost by a concurrent registry write")
	}
	if _, found := reloaded.Get("second-app"); !found {
		t.Fatal("second-app was lost by a concurrent registry write")
	}
}

func TestUpsertReloadsUnderCrossProcessLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "routes.json")
	reg1, err := NewRegistry(path)
	if err != nil {
		t.Fatal(err)
	}
	reg2, err := NewRegistry(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := reg1.Register("first-app", 18001, "", "/"); err != nil {
		t.Fatal(err)
	}
	if err := reg2.Register("second-app", 18002, "", "/"); err != nil {
		t.Fatal(err)
	}

	reloaded, err := NewRegistry(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, found := reloaded.Get("first-app"); !found {
		t.Fatal("first-app was lost by a concurrent Upsert")
	}
	if _, found := reloaded.Get("second-app"); !found {
		t.Fatal("second-app was lost by a concurrent Upsert")
	}
}

func TestReloadErrorIsReportedAndOldRoutesRetained(t *testing.T) {
	path := filepath.Join(t.TempDir(), "routes.json")
	reg, err := NewRegistry(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Register("keep-me", 18003, "", "/"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0600); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(path, future, future); err != nil {
		t.Fatal(err)
	}

	routes := reg.List()
	if len(routes) != 1 || routes[0].Name != "keep-me" {
		t.Fatalf("malformed reload discarded the previous routes: %+v", routes)
	}
	if reg.ReloadError() == nil {
		t.Fatal("expected ReloadError to report the malformed routes file")
	}
}

func TestWithFileLockSerializesWriters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "routes.json")
	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	firstDone := make(chan struct{})
	go func() {
		defer close(firstDone)
		_ = withFileLock(path, func() error {
			close(firstStarted)
			<-releaseFirst
			return nil
		})
	}()
	select {
	case <-firstStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("first lock holder never started")
	}

	secondDone := make(chan struct{})
	go func() {
		_ = withFileLock(path, func() error {
			close(secondDone)
			return nil
		})
	}()
	select {
	case <-secondDone:
		t.Fatal("second writer entered while the first lock was held")
	case <-time.After(100 * time.Millisecond):
	}

	close(releaseFirst)
	select {
	case <-firstDone:
	case <-time.After(2 * time.Second):
		t.Fatal("first lock holder did not finish")
	}
	select {
	case <-secondDone:
	case <-time.After(2 * time.Second):
		t.Fatal("second writer did not acquire the lock after release")
	}
}
