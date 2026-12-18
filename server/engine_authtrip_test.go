package server

import (
	"errors"
	"testing"
	"time"

	"github.com/Autumn-27/norma/harness"
)

func TestIsLLMAuthError(t *testing.T) {
	yes := []string{
		`anthropic: status 401: {"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`,
		"openai: status 403: forbidden",
		"invalid api key",
		"Unauthorized",
		"authentication failed",
	}
	for _, s := range yes {
		if !isLLMAuthError(errors.New(s)) {
			t.Errorf("isLLMAuthError(%q) = false, want true", s)
		}
	}
	no := []string{
		"429 rate limited",
		"status 500: internal error",
		"connection reset by peer",
		"context deadline exceeded",
	}
	for _, s := range no {
		if isLLMAuthError(errors.New(s)) {
			t.Errorf("isLLMAuthError(%q) = true, want false", s)
		}
	}
	if isLLMAuthError(nil) {
		t.Fatal("nil error must not be an auth error")
	}
}

func TestRetryableWorkerModelErrorSkipsAuth(t *testing.T) {
	authErr := errors.New(`anthropic: status 401: invalid x-api-key`)
	if retryableWorkerModelError(harness.ReasonModelError, authErr) {
		t.Fatal("auth errors must not replay through the generic model_error path")
	}
	if !retryableWorkerModelError(harness.ReasonModelError, errors.New("temporary network error")) {
		t.Fatal("transient errors should still replay")
	}
}

func TestLLMAuthHoldLifecycle(t *testing.T) {
	e := &Engine{}
	if e.llmAuthHeld() {
		t.Fatal("no hold initially")
	}
	e.tripLLMAuthHold(errors.New("status 401"))
	if !e.llmAuthHeld() {
		t.Fatal("hold should be active after trip")
	}
	if gen := e.llmAuthGen.Load(); gen != 1 {
		t.Fatalf("gen=%d, want 1", gen)
	}
	e.ClearLLMAuthHold()
	if e.llmAuthHeld() {
		t.Fatal("hold should be cleared")
	}
	if gen := e.llmAuthGen.Load(); gen != 2 {
		t.Fatalf("gen=%d after clear, want 2", gen)
	}
	// An expired window reads as not held even without Clear.
	e.llmAuthUntil.Store(time.Now().Add(-time.Second).UnixNano())
	if e.llmAuthHeld() {
		t.Fatal("expired window must allow claims")
	}
}