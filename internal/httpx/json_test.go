package httpx

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestEnvelopeHelpers(t *testing.T) {
	t.Run("OK writes strict 3-key envelope", func(t *testing.T) {
		rec := httptest.NewRecorder()
		OK(rec, map[string]int{"count": 3})
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
			t.Fatalf("unexpected content-type: %q", ct)
		}
		var env Envelope
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if !env.Success || env.Message != "" || env.Data == nil {
			t.Fatalf("unexpected envelope: %+v", env)
		}
	})

	t.Run("OKMessage preserves message", func(t *testing.T) {
		rec := httptest.NewRecorder()
		OKMessage(rec, "saved", []string{"a"})
		var env Envelope
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatal(err)
		}
		if !env.Success || env.Message != "saved" {
			t.Fatalf("unexpected envelope: %+v", env)
		}
	})

	t.Run("Fail sets status and null data", func(t *testing.T) {
		rec := httptest.NewRecorder()
		Fail(rec, http.StatusForbidden, "denied")
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403, got %d", rec.Code)
		}
		var raw map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
			t.Fatal(err)
		}
		if raw["success"] != false || raw["message"] != "denied" || raw["data"] != nil {
			t.Fatalf("unexpected fail payload: %+v", raw)
		}
	})

	t.Run("RawJSON writes unwrapped payload", func(t *testing.T) {
		rec := httptest.NewRecorder()
		RawJSON(rec, http.StatusCreated, map[string]any{"ok": true})
		if rec.Code != http.StatusCreated {
			t.Fatalf("expected 201, got %d", rec.Code)
		}
		var raw map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
			t.Fatal(err)
		}
		if raw["ok"] != true {
			t.Fatalf("unexpected raw payload: %+v", raw)
		}
	})
}
