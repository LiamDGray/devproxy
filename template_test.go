package main

import (
	"strings"
	"testing"
)

func TestGenerateMakefile(t *testing.T) {
	tests := []struct {
		name      string
		lang      string
		wantImage string
		wantDev   string
	}{
		{"my-py", "python", "python:3.12-slim", "uvicorn"},
		{"my-ts", "ts", "node:22-slim", "npm run dev"},
		{"my-go", "go", "golang:1.24-alpine", "go run"},
		{"my-rust", "rust", "rust:1.85-slim", "cargo run"},
		{"my-lisp", "lisp", "daewok/lisp-devel:latest", "sbcl"},
		{"my-lean", "lean4", "leanprover/lean4:latest", "lake"},
		{"my-ocaml", "ocaml", "ocaml/opam:debian-ocaml-5.2", "dune"},
		{"my-hs", "haskell", "haskell:9.8-slim", "cabal run"},
		{"my-elm", "elm", "node:22-slim", "elm"},
	}

	for _, tt := range tests {
		t.Run(tt.lang, func(t *testing.T) {
			content, err := GenerateMakefile(tt.name, tt.lang)
			if err != nil {
				t.Fatalf("unexpected error for lang %s: %v", tt.lang, err)
			}
			if !strings.Contains(content, tt.wantImage) {
				t.Errorf("lang %s: expected image %q in Makefile, got:\n%s", tt.lang, tt.wantImage, content)
			}
			if !strings.Contains(content, tt.wantDev) {
				t.Errorf("lang %s: expected dev snippet %q in Makefile, got:\n%s", tt.lang, tt.wantDev, content)
			}
			if strings.Contains(content, "USERNS_FLAG") {
				t.Errorf("lang %s: expected no USERNS_FLAG in Makefile", tt.lang)
			}
			if strings.Contains(content, "--userns") {
				t.Errorf("lang %s: expected no --userns flag in Makefile", tt.lang)
			}
			if !strings.Contains(content, "devproxy port") {
				t.Errorf("lang %s: expected devproxy port in Makefile", tt.lang)
			}
			if !strings.Contains(content, "RUNTIME ?= krun") {
				t.Errorf("lang %s: expected RUNTIME ?= krun in Makefile", tt.lang)
			}
			if !strings.Contains(content, "--runtime=$(RUNTIME)") {
				t.Errorf("lang %s: expected --runtime=$(RUNTIME) in Makefile", tt.lang)
			}
			if !strings.Contains(content, "AGENT_MOUNT") {
				t.Errorf("lang %s: expected AGENT_MOUNT in Makefile", tt.lang)
			}
			if !strings.Contains(content, "AGENT_CMD") {
				t.Errorf("lang %s: expected AGENT_CMD in Makefile", tt.lang)
			}
			if !strings.Contains(content, "TEST_NET ?= none") {
				t.Errorf("lang %s: expected TEST_NET ?= none in Makefile", tt.lang)
			}
			if !strings.Contains(content, "--net=$(TEST_NET)") {
				t.Errorf("lang %s: expected --net=$(TEST_NET) in Makefile", tt.lang)
			}
		})
	}

	// Unsupported lang
	_, err := GenerateMakefile("foo", "unsupported-lang-xyz")
	if err == nil {
		t.Fatalf("expected error for unsupported language, got nil")
	}
}
