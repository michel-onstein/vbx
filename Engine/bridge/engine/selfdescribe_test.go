package engine

import (
	"encoding/json"
	"strings"
	"testing"
)

func describeSession(t *testing.T) *Session {
	t.Helper()
	s, err := Open(OpenConfig{Describe: true})
	if err != nil {
		t.Fatalf("Open(Describe): %v", err)
	}
	return s
}

func describeCall(t *testing.T, s *Session, req string) ([]byte, error) {
	t.Helper()
	return s.Call("describe", []byte(req))
}

func TestDescribeLoadsNothingAndRefusesOtherMethods(t *testing.T) {
	s := describeSession(t)
	if _, err := s.Call("issues", nil); err == nil {
		t.Fatal("a describe session answered issues")
	}
	if _, err := s.Call("describe", []byte(`{"what":"capabilities"}`)); err != nil {
		t.Fatalf("capabilities: %v", err)
	}
}

func TestDescribeStampsTheClock(t *testing.T) {
	t.Setenv("SOURCE_DATE_EPOCH", "1788000000")
	s := describeSession(t)
	for _, what := range []string{"capabilities", "schema"} {
		out, err := describeCall(t, s, `{"what":"`+what+`"}`)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(out), `"generated_at":"2026-08-29T10:40:00Z"`) {
			t.Errorf("%s: generated_at is not the pinned clock", what)
		}
		if strings.Contains(string(out), selfDescribeStamp) {
			t.Errorf("%s: the capture's sentinel stamp leaked", what)
		}
	}
}

func TestDescribeSchemaForOneCommand(t *testing.T) {
	s := describeSession(t)
	out, err := describeCall(t, s, `{"what":"schema","command":"robot-triage"}`)
	if err != nil {
		t.Fatal(err)
	}
	var single struct {
		Command string          `json:"command"`
		Schema  json.RawMessage `json:"schema"`
	}
	if err := json.Unmarshal(out, &single); err != nil || single.Command != "robot-triage" || len(single.Schema) == 0 {
		t.Fatalf("single schema: %v %s", err, out)
	}
	_, err = describeCall(t, s, `{"what":"schema","command":"robot-trige"}`)
	if err == nil || !strings.HasPrefix(err.Error(), "Unknown command: robot-trige\nDid you mean: robot-triage\nAvailable commands:\n  bead-history") {
		t.Fatalf("unknown schema command: %v", err)
	}
}

func TestDescribeDocsTopics(t *testing.T) {
	s := describeSession(t)
	for _, topic := range docsTopics {
		out, err := describeCall(t, s, `{"what":"docs","topic":"`+topic+`"}`)
		if err != nil {
			t.Fatalf("%s: %v", topic, err)
		}
		var payload map[string]any
		if err := json.Unmarshal(out, &payload); err != nil || payload["topic"] != topic {
			t.Errorf("%s: %v %v", topic, err, payload["topic"])
		}
	}
	out, err := describeCall(t, s, `{"what":"docs","topic":"gide"}`)
	if err != nil {
		t.Fatal(err)
	}
	var bad map[string]any
	if err := json.Unmarshal(out, &bad); err != nil {
		t.Fatal(err)
	}
	if bad["error"] != "Unknown topic: gide" || bad["did_you_mean"] != "guide" ||
		bad["suggested_action"] != "Run `bv --robot-docs guide`" || bad["version"] != "v0.30.0" {
		t.Errorf("unknown topic payload: %v", bad)
	}
	out, _ = describeCall(t, s, `{"what":"docs","topic":"zzzzzzzzzzzz"}`)
	if !strings.Contains(string(out), "Run `bv --robot-docs guide` or `bv --robot-docs all`") {
		t.Errorf("no-suggestion payload: %s", out)
	}
}

func TestDescribeHelpIsBvsText(t *testing.T) {
	s := describeSession(t)
	out, err := describeCall(t, s, `{"what":"help"}`)
	if err != nil {
		t.Fatal(err)
	}
	var reply struct{ Message string }
	if err := json.Unmarshal(out, &reply); err != nil || !strings.HasPrefix(reply.Message, "bv (Beads Viewer) AI Agent Interface") {
		t.Fatalf("help: %v", err)
	}
}

func TestSuggestClosestMatchesBv(t *testing.T) {
	if got := suggestClosest("exampls", docsTopics); got != "examples" {
		t.Errorf("got %q", got)
	}
	if got := suggestClosest("", docsTopics); got != "" {
		t.Errorf("empty value suggested %q", got)
	}
}
