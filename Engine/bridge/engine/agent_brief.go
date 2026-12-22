package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Dicklesworthstone/beads_viewer/pkg/analysis"
	"github.com/Dicklesworthstone/beads_viewer/pkg/export"
	"github.com/Dicklesworthstone/beads_viewer/pkg/hooks"
	"github.com/Dicklesworthstone/beads_viewer/pkg/model"
)

// bv's --agent-brief (cmd/bv/main.go, v0.30.0): a directory of the files an
// agent reads before it picks up work — the triage, the insights, the
// priority brief, jq helpers, the execution plan, the drift, and the data
// companions --export-pages writes (site_companions.go) — with a meta.json
// listing what was written. Each file is bv's bytes: the robot envelope
// around its payload, indented where bv indents it. history.json is the
// time-travel history (site_history.go), whose file hotspots and orphan
// count brief.md reports.

// agentBriefRequest is --agent-brief with the flags it reads: everything the
// priority brief reads, and the directory to write.
type agentBriefRequest struct {
	priorityBriefRequest
	// OutputDir is the directory the bundle is written into. Required.
	OutputDir string `json:"output_dir"`
	// IncludeHistory is bv's --pages-include-history, true when absent.
	IncludeHistory *bool `json:"include_history"`
}

// agentBriefPayload is what the CLI prints: bv's progress lines and the
// export hooks' output, in the order bv prints them.
type agentBriefPayload struct {
	OutputDir string `json:"output_dir"`
	// Written lists each file as bv announces it, with its count where bv
	// gives one ("plan.json (2 tracks)").
	Written []string `json:"written"`
	// Announced is whether bv had printed its "Generating" line before an
	// Error: a failure from the directory onwards follows it.
	Announced      bool   `json:"announced"`
	Error          string `json:"error,omitempty"`
	HookPreOutput  string `json:"hook_pre_output,omitempty"`
	HookPostOutput string `json:"hook_post_output,omitempty"`
	HookError      string `json:"hook_error,omitempty"`
}

// agentBrief writes bv's agent brief bundle.
func (s *Session) agentBrief(req []byte) ([]byte, error) {
	r, err := decodeRequired[agentBriefRequest](req, fmt.Errorf("agent_brief requires an \"output_dir\""))
	if err != nil {
		return nil, err
	}
	if r.OutputDir == "" {
		return nil, fmt.Errorf("agent_brief requires a non-empty \"output_dir\"")
	}
	var payload agentBriefPayload
	payload.OutputDir = r.OutputDir
	fail := func(format string, args ...any) ([]byte, error) {
		payload.Error = fmt.Sprintf(format, args...)
		return json.Marshal(payload)
	}
	if info, err := os.Lstat(filepath.Clean(r.OutputDir)); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return fail("Error creating directory: refusing symlink output directory %s", r.OutputDir)
	}

	v, err := s.view(r.scopeRequest)
	if err != nil {
		return nil, err
	}
	g, err := s.graphScopeFor(r.scopeRequest)
	if err != nil {
		return nil, err
	}
	plan, err := s.triagePlan(r.triageRequest, v, g)
	if err != nil {
		return nil, err
	}
	v = plan.view
	now := robotNow()
	all := s.issuesForBrief()

	// Everything but the triage reads bv's dispatch context, whose scope
	// carries the --graph-root too: the subgraph, its candidates and its
	// envelope (vbx-i8ak). The triage takes the root through its own plan.
	ctxScope := r.scopeRequest
	ctxScope.GraphRoot = strings.TrimSpace(r.GraphRoot)
	cv, cg := v, g
	if ctxScope.rooted() {
		if cv, err = s.view(ctxScope); err != nil {
			return nil, err
		}
		if cg, err = s.graphScopeFor(ctxScope); err != nil {
			return nil, err
		}
	}

	executor, err := s.briefHooks(r.priorityBriefRequest, r.OutputDir, "bundle", len(all), &payload)
	if err != nil {
		return nil, err
	}
	if payload.HookError != "" {
		return json.Marshal(payload)
	}

	// bv validates --diff-since before it creates the directory, so a bad
	// revision writes nothing.
	var diffJSON []byte
	var scopedDiff *scopedDiffResult
	if r.DiffSince != "" {
		scopedDiff, err = s.scopedDiff(r.DiffSince, r.scopeRequest)
		if err != nil {
			return fail("Error computing diff since %s: %v", r.DiffSince, err)
		}
		if diffJSON, err = s.exportDiffPayload(r.DiffSince, r.scopeRequest, v.dataHash, now); err != nil {
			return fail("Error encoding diff since %s: %v", r.DiffSince, err)
		}
	}
	payload.Announced = true
	if err := os.MkdirAll(r.OutputDir, 0o755); err != nil {
		return fail("Error creating directory: %v", err)
	}
	write := func(name string, data []byte) error {
		return export.SafeWriteOutput(filepath.Join(r.OutputDir, name), data, 0o644)
	}

	// triage.json: the full-config triage, grouped by track and by label,
	// with the feedback beside it.
	triage, drifted := s.briefTriageResult(r.priorityBriefRequest, g, plan, true, now)
	triageJSON, err := s.indentedSortedEnvelope(struct {
		analysis.TriageResult
		Feedback *analysis.FeedbackJSON `json:"feedback,omitempty"`
	}{triage, s.feedbackBlock()}, v)
	if err != nil {
		return fail("Error encoding triage authority: %v", err)
	}
	if err := write("triage.json", triageJSON); err != nil {
		return fail("Error writing triage.json: %v", err)
	}
	payload.Written = append(payload.Written, "triage.json")

	// insights.json: the --robot-insights payload, indented, as bv's brief
	// builds it — with --robot-max-results and --force-full-analysis, and
	// the source's readiness: bv's brief adds no not-ready label-class here.
	// Its maps keep bv's limit of 200 whatever --robot-max-results says.
	insightsData, insightsView, err := s.insightsPayload(insightsRequest{
		IncludeInactive:   r.IncludeInactive,
		MaxResults:        r.MaxResults,
		ForceFullAnalysis: r.ForceFullAnalysis,
		scopeRequest:      ctxScope,
	})
	if err != nil {
		return fail("Error generating insights: %v", err)
	}
	insights, err := s.insightsEnvelope(insightsData, insightsView)
	if err != nil {
		return fail("Error generating insights: %v", err)
	}
	if insights, err = indentJSON(insights); err != nil {
		return fail("Error marshaling insights: %v", err)
	}
	if err := write("insights.json", insights); err != nil {
		return fail("Error writing insights.json: %v", err)
	}
	payload.Written = append(payload.Written, "insights.json")

	files := []string{"triage.json", "insights.json", "brief.md", "helpers.md"}
	scoped := all
	if cg.candidates != nil {
		scoped = make([]model.Issue, 0, len(cg.candidates))
		for _, iss := range all {
			if cg.candidates[iss.ID] {
				scoped = append(scoped, iss)
			}
		}
	}

	// The execution plan, for plan.json and the brief's parallel tracks.
	execPlan, _, planErr := s.executionPlan(planRequest{
		scopeRequest: ctxScope, NotReadyLabels: r.NotReadyLabels, MaxResults: r.MaxResults,
	})
	var planJSON []byte
	var tracks []export.PriorityBriefTrackSummary
	if planErr == nil {
		for _, tr := range execPlan.Tracks {
			if len(tracks) >= 5 {
				break
			}
			summary := export.PriorityBriefTrackSummary{TrackID: tr.TrackID, ItemCount: len(tr.Items), Reason: tr.Reason}
			if len(tr.Items) > 0 {
				summary.TopIssueID = tr.Items[0].ID
				summary.TopIssueTitle = tr.Items[0].Title
			}
			tracks = append(tracks, summary)
		}
		raw, err := s.envelope(struct {
			Plan analysis.ExecutionPlan `json:"plan"`
		}{execPlan}, cv.dataHash, cv.scope, envelopeFull)
		if err == nil {
			planJSON, _ = indentJSON(raw)
		}
	}

	// The time-travel history, for history.json and the brief's hotspots.
	var history *TimeTravelHistory
	if r.IncludeHistory == nil || *r.IncludeHistory {
		history, _ = s.timeTravelHistory(scoped, all)
	}

	// brief.md
	config := s.briefConfig(r.priorityBriefRequest, v, g, plan, drifted, now)
	config.ExecutionTracks = tracks
	if history != nil {
		config.OrphanCommitCount = len(history.Orphans)
		limit := 5
		if r.MaxResults > 0 {
			limit = r.MaxResults
		}
		for _, fh := range history.FileHotspots {
			if fh.TotalBeads < 2 {
				continue
			}
			config.FileHotspots = append(config.FileHotspots, export.PriorityBriefHotspotSummary{
				Path: fh.Path, TotalBeads: fh.TotalBeads, OpenBeads: fh.OpenBeads,
			})
			if len(config.FileHotspots) >= limit {
				break
			}
		}
	}
	if scopedDiff != nil {
		config.Diff = scopedDiff.diff
		config.DiffSince = r.DiffSince
	}
	brief, err := export.GeneratePriorityBriefFromTriageJSON(triageJSON, config)
	if err != nil {
		return fail("Error generating brief: %v", err)
	}
	if !s.claimsProven() {
		brief = "> Readiness is provisional; inspect source_authority in triage.json before claiming work.\n\n" + brief
	}
	if err := write("brief.md", []byte(brief)); err != nil {
		return fail("Error writing brief.md: %v", err)
	}
	payload.Written = append(payload.Written, "brief.md")
	if err := write("helpers.md", []byte(agentBriefHelpers())); err != nil {
		return fail("Error writing helpers.md: %v", err)
	}
	payload.Written = append(payload.Written, "helpers.md")

	// The optional companions: each written when bv would, and an earlier
	// bundle's copy removed when not, so meta.json never lists a stale file.
	companion := func(name string, data []byte, note string) {
		if len(data) > 0 && write(name, data) == nil {
			files = append(files, name)
			payload.Written = append(payload.Written, strings.TrimSpace(name+" "+note))
			return
		}
		pruneBundleFile(r.OutputDir, name)
	}
	if len(planJSON) > 0 && write("plan.json", planJSON) == nil {
		files = append(files, "plan.json")
		payload.Written = append(payload.Written, fmt.Sprintf("plan.json (%d tracks)", len(execPlan.Tracks)))
	}
	var driftJSON []byte
	driftCount := 0
	if drifted != nil && drifted.result != nil {
		driftCount = len(drifted.result.Alerts)
		if raw, err := s.sortedEnvelopeIn(drifted.result, v.dataHash, v.scope); err == nil {
			driftJSON, _ = indentJSON(raw)
		}
	}
	companion("drift.json", driftJSON, fmt.Sprintf("(%d alerts)", driftCount))

	stats := s.agentBriefStats(cg, r.ForceFullAnalysis, now)
	ctx := agentExportScope(cg, cv)
	suggestions, _ := s.exportSuggestionsPayload(ctx, scoped, cg.issues, cv.dataHash, now)
	companion("suggestions.json", suggestions, fmt.Sprintf("(%d suggestions)", jsonArrayLen(suggestions, "suggestions")))
	labels, _ := s.exportLabelsPayload(ctx, scoped, cg.issues, stats, cv.dataHash, now)
	companion("labels.json", labels, fmt.Sprintf("(%d labels)", jsonArrayLen(labels, "labels")))
	forecast, _ := s.exportForecastPayload(ctx, scoped, cg.issues, stats, cv.dataHash, r.IncludeInactive, now)
	companion("forecast.json", forecast, "")
	sprints, _ := s.exportSprintsPayload(ctx, scoped, cg.issues, stats, cv.dataHash, now)
	companion("sprints.json", sprints, fmt.Sprintf("(%d sprints)", jsonArrayLen(sprints, "sprints")))
	var historyJSON []byte
	historyCount := 0
	if history != nil {
		historyJSON, _ = json.Marshal(history)
		historyCount = len(history.Commits)
	}
	companion("history.json", historyJSON, fmt.Sprintf("(%d commits)", historyCount))
	if len(diffJSON) > 0 {
		if err := write("diff.json", diffJSON); err != nil {
			return fail("Error writing diff.json: %v", err)
		}
		files = append(files, "diff.json")
		payload.Written = append(payload.Written, fmt.Sprintf("diff.json (since %s)", r.DiffSince))
	} else {
		pruneBundleFile(r.OutputDir, "diff.json")
	}
	files = append(files, "meta.json")

	count := len(all)
	if cg.candidates != nil {
		count = len(cg.candidates)
	}
	meta, err := s.envelope(struct {
		IssueCount int      `json:"issue_count"`
		Files      []string `json:"files"`
	}{count, files}, cv.dataHash, cv.scope, envelopeFull)
	if err == nil {
		meta, err = indentJSON(meta)
	}
	if err != nil {
		return nil, err
	}
	if err := write("meta.json", meta); err != nil {
		return fail("Error writing meta.json: %v", err)
	}
	payload.Written = append(payload.Written, "meta.json")

	s.briefPostHooks(executor, r.OutputDir, &payload)
	return json.Marshal(payload)
}

// agentBriefStats is bv's agentFullStats: the scope's graph — the subgraph,
// under a --graph-root — analysed with the feedback weights, under the full
// configuration when asked.
func (s *Session) agentBriefStats(g graphScope, forceFull bool, now time.Time) *analysis.GraphStats {
	analyzer := g.analyzer(s.readinessIndex())
	analyzer.SetNow(now)
	if w := s.feedbackWeights(); w != nil {
		analyzer.SetWeights(*w)
	}
	if forceFull {
		full := analysis.FullAnalysisConfig()
		analyzer.SetConfig(&full)
	}
	stats := analyzer.Analyze()
	return &stats
}

// sortedEnvelopeIn is sortedEnvelope under a scope: bv's withEnvelope with
// the scoped context's envelope.
func (s *Session) sortedEnvelopeIn(payload any, dataHash string, scope provenanceScope) ([]byte, error) {
	raw, err := s.envelope(payload, dataHash, scope, envelopeOverride)
	if err != nil {
		return nil, err
	}
	merged := map[string]json.RawMessage{}
	if err := json.Unmarshal(raw, &merged); err != nil {
		return nil, err
	}
	return json.Marshal(merged)
}

// indentedSortedEnvelope is bv's withEnvelope followed by MarshalIndent.
func (s *Session) indentedSortedEnvelope(payload any, v robotView) ([]byte, error) {
	raw, err := s.sortedEnvelopeIn(payload, v.dataHash, v.scope)
	if err != nil {
		return nil, err
	}
	return indentJSON(raw)
}

// indentJSON is json.MarshalIndent's layout for bytes already encoded:
// MarshalIndent is Marshal followed by exactly this.
func indentJSON(raw []byte) ([]byte, error) {
	var out bytes.Buffer
	if err := json.Indent(&out, raw, "", "  "); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// jsonArrayLen is the length of the array at key in a JSON object, zero
// when either is missing.
func jsonArrayLen(raw []byte, key string) int {
	var doc map[string]json.RawMessage
	if json.Unmarshal(raw, &doc) != nil {
		return 0
	}
	var items []json.RawMessage
	if json.Unmarshal(doc[key], &items) != nil {
		return 0
	}
	return len(items)
}

// pruneBundleFile is bv's pruneManagedDirFile: an earlier bundle's file is
// removed when this one does not write it, unless it is not a regular file.
func pruneBundleFile(dir, name string) {
	path := filepath.Join(dir, name)
	if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() {
		_ = os.Remove(path)
	}
}

// briefHooks runs the export hooks' pre-export step for a brief written to
// path, recording its output in payload. A refusal to run is an error; a
// failing hook is payload.HookError.
func (s *Session) briefHooks(
	r priorityBriefRequest, path, format string, count int, payload *agentBriefPayload,
) (*hooks.Executor, error) {
	hooksDir := ""
	if s.config.ExportHooks {
		hooksDir = r.HooksDir
		if hooksDir == "" {
			hooksDir, _ = os.Getwd()
		}
	}
	executor, err := hooks.RunHooks(hooksDir, hooks.ExportContext{
		ExportPath:   path,
		ExportFormat: format,
		IssueCount:   count,
		Timestamp:    robotNow(),
	}, !s.config.ExportHooks, hooks.ExecutionOptions{TrustDigest: r.TrustHooks, AllowEnv: r.HookEnv})
	if err != nil || executor == nil {
		return executor, err
	}
	var pre strings.Builder
	executor.SetLogger(func(msg string) { fmt.Fprintf(&pre, "  → %s\n", msg) })
	if err := executor.RunPreExport(); err != nil {
		payload.HookError = fmt.Sprintf("pre-export hook failed: %v", err)
	}
	payload.HookPreOutput = pre.String()
	return executor, nil
}

// briefPostHooks runs the post-export step and records its output.
func (s *Session) briefPostHooks(executor *hooks.Executor, path string, payload *agentBriefPayload) {
	if executor == nil {
		return
	}
	var post strings.Builder
	executor.SetLogger(func(msg string) { fmt.Fprintf(&post, "  → %s\n", msg) })
	postErr := executor.RunPostExport()
	if len(executor.Results()) > 0 {
		fmt.Fprintln(&post, executor.Summary())
	}
	payload.HookPostOutput = post.String()
	if postErr != nil {
		payload.HookError = fmt.Sprintf("Error: %v (export written to %s)", postErr, path)
	}
}
