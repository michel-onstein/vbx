package engine

import (
	"strings"
	"testing"
)

// vbx-o9e4: every request is decoded by one helper, so a malformed request is
// an error naming the request as malformed — never a missing field (recipes),
// never silently the defaults (insights).
func TestMalformedRequestIsAnErrorEverywhere(t *testing.T) {
	s := openDemo(t)
	methods := []string{
		"triage", "suggest", "priority", "insights", "graph_export", "alerts",
		"baseline_save", "capacity", "forecast", "export_report", "export_site",
		"search", "recipe_apply", "recipe_resolve", "recipe_save", "recipe_delete",
		"history", "causality", "commit_patch", "triage_feedback_record",
		"correlation_confirm", "correlation_reject", "correlation_ignore", "probe", "toon",
		"sprint_show", "snapshot_at", "diff", "priority_brief", "agent_brief", "emit_script", "export_graph",
	}
	for _, m := range methods {
		_, err := s.Call(m, []byte(`{"not json`))
		if err == nil {
			t.Errorf("%s: malformed request produced no error", m)
			continue
		}
		if !strings.Contains(err.Error(), "malformed request") {
			t.Errorf("%s: error %q does not report a malformed request", m, err)
		}
	}
}

// Unknown keys are tolerated by decision (see decodeInto): a sender ahead of
// the engine must keep working.
func TestUnknownRequestKeysAreIgnored(t *testing.T) {
	type opts struct {
		Limit int `json:"limit"`
	}
	r, err := decode[opts]([]byte(`{"limit": 3, "history_limt": 9}`))
	if err != nil || r.Limit != 3 {
		t.Fatalf("decode = %+v, %v", r, err)
	}
}

func TestDecodeAbsentRequestIsZero(t *testing.T) {
	type opts struct{ Limit int }
	for _, req := range [][]byte{nil, {}, []byte("  \n")} {
		if r, err := decode[opts](req); err != nil || r.Limit != 0 {
			t.Errorf("decode(%q) = %+v, %v", req, r, err)
		}
	}
}
