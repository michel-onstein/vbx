package main

import (
	"encoding/json"
	"strings"
	"testing"
)

type envelopeShape struct {
	OK     bool            `json:"ok"`
	Error  string          `json:"error"`
	Data   json.RawMessage `json:"data"`
	Handle int64           `json:"handle"`
}

func decode(t *testing.T, s string) envelopeShape {
	t.Helper()
	var e envelopeShape
	if err := json.Unmarshal([]byte(s), &e); err != nil {
		t.Fatalf("not an envelope: %q: %v", s, err)
	}
	return e
}

// A panic in the engine must reach Swift as an error envelope carrying the
// panic and its stack — not as a nil return that reads as "no response".
func TestGuardedReturnsPanicEnvelope(t *testing.T) {
	out := guarded(func() (json.RawMessage, int64, error) {
		var m map[string]int
		m["boom"] = 1 // nil map write panics
		return nil, 0, nil
	})
	e := decode(t, out)
	if e.OK {
		t.Fatalf("a panic produced ok: %s", out)
	}
	if !strings.Contains(e.Error, "engine panic") || !strings.Contains(e.Error, "goroutine") {
		t.Fatalf("envelope lacks the panic and its stack: %q", e.Error)
	}
}

func TestGuardedPassesResultsThrough(t *testing.T) {
	e := decode(t, guarded(func() (json.RawMessage, int64, error) {
		return json.RawMessage(`{"a":1}`), 7, nil
	}))
	if !e.OK || e.Handle != 7 || string(e.Data) != `{"a":1}` {
		t.Fatalf("unexpected envelope %+v", e)
	}
}

func TestCallSessionErrorsAreEnvelopes(t *testing.T) {
	e := decode(t, guarded(func() (json.RawMessage, int64, error) {
		return callSession(424242, "x", true, "")
	}))
	if e.OK || !strings.Contains(e.Error, "invalid handle") {
		t.Fatalf("unexpected envelope %+v", e)
	}
}
