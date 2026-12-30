package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRedirectRewriterSupportsResponseControllerFlush(t *testing.T) {
	rec := httptest.NewRecorder()
	rw := &redirectRewriter{ResponseWriter: rec, prefix: "/app"}

	if err := http.NewResponseController(rw).Flush(); err != nil {
		t.Fatalf("Flush through redirectRewriter: %v", err)
	}
	if rw.Unwrap() != rec {
		t.Fatal("redirectRewriter.Unwrap did not return the wrapped ResponseWriter")
	}
}
