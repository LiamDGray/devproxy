package main

import (
	"fmt"
	"strings"
)

type PolyglotProfile struct {
	BaseImage    string
	CacheVolumes []string
	DevCmd       string
	TestCmd      string
	ShellCmd     string
}

var polyglotProfiles = map[string]PolyglotProfile{
	"python": {
		BaseImage: "docker.io/library/python:3.12-slim",
		CacheVolumes: []string{
			"-v devproxy-pip-cache:/root/.cache/pip:Z",
		},
		DevCmd:   `sh -c "pip install -q -r requirements.txt 2>/dev/null || true; python -m uvicorn main:app --host 0.0.0.0 --port $$(PORT) --reload"`,
		TestCmd:  `python -m pytest`,
		ShellCmd: `bash`,
	},
	"node": {
		BaseImage: "docker.io/library/node:22-slim",
		CacheVolumes: []string{
			"-v devproxy-npm-cache:/root/.npm:Z",
		},
		DevCmd:   `sh -c "npm install 2>/dev/null || true; npm run dev -- -p $$(PORT)"`,
		TestCmd:  `npm test`,
		ShellCmd: `sh`,
	},
	"go": {
		BaseImage: "docker.io/library/golang:1.24-alpine",
		CacheVolumes: []string{
			"-v devproxy-go-cache:/go/pkg/mod:Z",
		},
		DevCmd:   `go run .`,
		TestCmd:  `go test ./...`,
		ShellCmd: `sh`,
	},
	"rust": {
		BaseImage: "docker.io/library/rust:1.85-slim",
		CacheVolumes: []string{
			"-v devproxy-cargo-cache:/usr/local/cargo/registry:Z",
			"-v devproxy-cargo-git:/usr/local/cargo/git:Z",
		},
		DevCmd:   `cargo run`,
		TestCmd:  `cargo test`,
		ShellCmd: `bash`,
	},
	"lisp": {
		BaseImage: "docker.io/daewok/lisp-devel:latest",
		CacheVolumes: []string{
			"-v devproxy-quicklisp-cache:/root/quicklisp:Z",
		},
		DevCmd:   `sbcl --load run.lisp`,
		TestCmd:  `sbcl --load test.lisp`,
		ShellCmd: `sbcl`,
	},
	"lean4": {
		BaseImage: "docker.io/leanprover/lean4:latest",
		CacheVolumes: []string{
			"-v devproxy-lake-cache:/root/.elan:Z",
		},
		DevCmd:   `lake exe run`,
		TestCmd:  `lake test`,
		ShellCmd: `bash`,
	},
	"ocaml": {
		BaseImage: "docker.io/ocaml/opam:debian-ocaml-5.2",
		CacheVolumes: []string{
			"-v devproxy-opam-cache:/home/opam/.opam:Z",
		},
		DevCmd:   `dune exec ./main.exe`,
		TestCmd:  `dune runtest`,
		ShellCmd: `bash`,
	},
	"haskell": {
		BaseImage: "docker.io/library/haskell:9.8-slim",
		CacheVolumes: []string{
			"-v devproxy-cabal-cache:/root/.cabal:Z",
		},
		DevCmd:   `cabal run`,
		TestCmd:  `cabal test`,
		ShellCmd: `bash`,
	},
	"elm": {
		BaseImage: "docker.io/library/node:22-slim",
		CacheVolumes: []string{
			"-v devproxy-npm-cache:/root/.npm:Z",
			"-v devproxy-elm-cache:/root/.elm:Z",
		},
		DevCmd:   `npx --yes elm-live src/Main.elm --port $$(PORT) --host 0.0.0.0`,
		TestCmd:  `npx --yes elm-test`,
		ShellCmd: `sh`,
	},
}

var langAliases = map[string]string{
	"py":          "python",
	"python":      "python",
	"node":        "node",
	"nodejs":      "node",
	"js":          "node",
	"javascript":  "node",
	"ts":          "node",
	"typescript":  "node",
	"go":          "go",
	"golang":      "go",
	"rs":          "rust",
	"rust":        "rust",
	"lisp":        "lisp",
	"cl":          "lisp",
	"common-lisp": "lisp",
	"lean":        "lean4",
	"lean4":       "lean4",
	"ocaml":       "ocaml",
	"ml":          "ocaml",
	"hs":          "haskell",
	"haskell":     "haskell",
	"elm":         "elm",
}

// GenerateMakefile generates a zero-build containerized Makefile for an application
func GenerateMakefile(name, lang string) (string, error) {
	normLang := strings.ToLower(strings.TrimSpace(lang))
	canonical, exists := langAliases[normLang]
	if !exists {
		return "", fmt.Errorf("unsupported language %q; supported: python, node, ts, go, rust, lisp, lean4, ocaml, haskell, elm", lang)
	}

	profile := polyglotProfiles[canonical]

	var volLines []string
	for _, v := range profile.CacheVolumes {
		volLines = append(volLines, fmt.Sprintf("\t\t%s \\", v))
	}
	cacheSection := ""
	if len(volLines) > 0 {
		cacheSection = strings.Join(volLines, "\n") + "\n"
	}

	sanitizedName := sanitizeName(name)

	makefile := fmt.Sprintf(`APP_NAME ?= %s
PORT ?= $(shell devproxy port $(APP_NAME) 2>/dev/null || devproxy alloc $(APP_NAME))
IMAGE ?= %s
RUNTIME ?= krun
TEST_NET ?= none
USERNS_FLAG ?= $(if $(filter krun,$(RUNTIME)),,--userns=keep-id)
AGENT_BIN ?= $(HOME)/.local/bin/krun-touch-agent
AGENT_MOUNT ?= $(if $(filter krun,$(RUNTIME)),$(if $(wildcard $(AGENT_BIN)),-v $(AGENT_BIN):/usr/local/bin/krun-touch-agent:ro,Z,),)
AGENT_CMD ?= $(if $(filter krun,$(RUNTIME)),which krun-touch-agent >/dev/null 2>&1 && krun-touch-agent -app $(APP_NAME) -mount /app & ,)

.PHONY: dev test stop shell clean

dev:
	podman rm -f $(APP_NAME) 2>/dev/null || true
	podman run -d --name $(APP_NAME) \
		--runtime=$(RUNTIME) \
		-p 127.0.0.1:$(PORT):$(PORT) \
		-e PORT=$(PORT) \
		-v "$$(pwd)":/app:Z \
%s		$(AGENT_MOUNT) \
		-w /app \
		$(USERNS_FLAG) \
		$(IMAGE) sh -c "$(AGENT_CMD)%s"
	@echo "Started $(APP_NAME) on http://localhost:8000/$(APP_NAME) (direct port $(PORT))"

test:
	podman run --rm \
		--runtime=$(RUNTIME) \
		--net=$(TEST_NET) \
		-v "$$(pwd)":/app:Z \
%s		-w /app \
		$(USERNS_FLAG) \
		$(IMAGE) %s

shell:
	podman run -it --rm \
		--runtime=$(RUNTIME) \
		-p 127.0.0.1:$(PORT):$(PORT) \
		-e PORT=$(PORT) \
		-v "$$(pwd)":/app:Z \
%s		$(AGENT_MOUNT) \
		-w /app \
		$(USERNS_FLAG) \
		$(IMAGE) %s

stop:
	podman stop -t 2 $(APP_NAME) 2>/dev/null || true
	podman rm -f $(APP_NAME) 2>/dev/null || true

clean: stop
	@echo "Clean completed"
`,
		sanitizedName,
		profile.BaseImage,
		cacheSection,
		profile.DevCmd,
		cacheSection,
		profile.TestCmd,
		cacheSection,
		profile.ShellCmd,
	)

	return makefile, nil
}
