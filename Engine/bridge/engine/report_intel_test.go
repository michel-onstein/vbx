package engine

import (
	"encoding/json"
	"strings"
	"testing"
)

// bv v0.30.0 renders the report's decision intel — global capacity (Graham
// bounds), the top suggestions, cascades and drift — in Markdown, HTML and
// JSON alike. vbx-987b.4.7.
func TestReportsCarryDecisionIntelInEveryFormat(t *testing.T) {
	s, _ := openReportFixture(t)

	for _, format := range []string{"markdown", "html"} {
		r := call[reportShape](t, s, "export_report", map[string]any{"format": format})
		if !strings.Contains(r.Content, "Global Backlog Capacity (Graham Bounds)") {
			t.Errorf("%s report has no Global Backlog Capacity section", format)
		}
	}

	r := call[reportShape](t, s, "export_report", map[string]any{"format": "json"})
	var body map[string]json.RawMessage
	if err := json.Unmarshal([]byte(r.Content), &body); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"decision_intel", "global_capacity"} {
		if _, ok := body[key]; !ok {
			t.Errorf("JSON report has no %q", key)
		}
	}
}
